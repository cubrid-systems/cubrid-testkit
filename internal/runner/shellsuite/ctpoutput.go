package shellsuite

import "strings"

// ctpOutput is what CTP's shell runner makes of a script's standard output
// before anything reads it, writes it to a log, or puts it in feedback.log.
//
// In local mode SSHConnect.execute hands the script to LocalInvoker.exec, whose
// StreamReader reads the output through an InputStreamReader in the JVM's
// default charset and a BufferedReader, and appends each line it returns with
// "\n"; extractOutput then trims the result. The default charset is UTF-8
// under a UTF-8 locale, which is what the gate's host ran CTP under
// (file.encoding=UTF-8). So between the case and the log there are three
// changes, and each one shows when the output is not plain text:
//
//   - A byte that is not UTF-8 becomes U+FFFD. Cases print EUC-KR (csql's
//     Korean messages, the Korean in a case's own sed expressions), and CTP's
//     logs carry replacement characters where testkit's carried the bytes.
//   - "\r" ends a line, as "\n" and "\r\n" do. loaddb -v draws its progress with
//     "\r"; under CTP each step is a line, and _15_backupdb's test_local.log was
//     111,000 lines longer than testkit's.
//   - Whitespace and control characters at either end are gone (String.trim).
//     The monitor's "KILL TESTCASE TREE (x.sh):<pids>" kept the space after the
//     last pid, in monitor_<envId>.log, which is a verdict file.
//
// All three were measured against JDK 8 (ctpoutput_test.go), and found by
// comparing the two runners over shell/_01_utility
// (docs/project/evidence/shell-gate-ctp-develop.md).
//
// Over SSH only the first and the last happen. CTP's SSH path collects the
// bytes, decodes them at once with ByteArrayOutputStream.toString, and trims
// in extractOutput: no readLine, so a "\r" stays where it was.
func ctpOutput(stdout string, overSSH bool) string {
	if overSSH {
		return javaTrim(decodeJava8UTF8(stdout))
	}
	var b strings.Builder
	b.Grow(len(stdout))
	for _, line := range readLines(decodeJava8UTF8(stdout)) {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return javaTrim(b.String())
}

// javaTrim is String.trim: every character at or below U+0020 goes from both
// ends, which is more than strings.TrimSpace takes (NUL and the other controls)
// and less (no Unicode spaces).
func javaTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
}

// readLines splits as BufferedReader.readLine does: a line ends at "\n", "\r"
// or "\r\n", and what follows the last end is a line if it is not empty.
func readLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\n':
			lines = append(lines, s[start:i])
			start = i + 1
		case '\r':
			lines = append(lines, s[start:i])
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

const replacement = "\uFFFD"

func continuation(b byte) bool { return b&0xC0 == 0x80 }

// decodeJava8UTF8 decodes as JDK 8's UTF-8 decoder does with the REPLACE
// action, and returns the text as UTF-8 again.
//
// Neither of Go's own ways gives it. JDK 8 replaces the longest prefix of a
// sequence that could still have been valid with one U+FFFD
// (sun.nio.cs.UTF_8.Decoder, malformedN), and at the end of the input every
// byte left over in an unfinished sequence with one. utf8.DecodeRune gives one
// per byte, too many: E0 A1 followed by an ASCII byte is one U+FFFD in Java and
// two that way, and an encoded surrogate, ED A0 80, one against three.
// strings.ToValidUTF8 gives one per run of bad bytes, too few: C0 C7 is two in
// Java and one that way.
func decodeJava8UTF8(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	n := len(s)
	for i := 0; i < n; {
		b1 := s[i]
		switch {
		case b1 < 0x80:
			b.WriteByte(b1)
			i++

		case b1 >= 0xC2 && b1 <= 0xDF:
			if n-i < 2 { // the input ends inside the sequence
				b.WriteString(replacement)
				i = n
				continue
			}
			if !continuation(s[i+1]) {
				b.WriteString(replacement)
				i++
				continue
			}
			b.WriteString(s[i : i+2])
			i += 2

		case b1 >= 0xE0 && b1 <= 0xEF:
			if n-i < 3 {
				if n-i > 1 && malformed3Prefix(b1, s[i+1]) {
					b.WriteString(replacement)
					i++
					continue
				}
				b.WriteString(replacement)
				i = n
				continue
			}
			b2, b3 := s[i+1], s[i+2]
			if malformed3Prefix(b1, b2) {
				b.WriteString(replacement)
				i++
				continue
			}
			if !continuation(b3) {
				b.WriteString(replacement)
				i += 2
				continue
			}
			if b1 == 0xED && b2 >= 0xA0 { // a surrogate, U+D800..U+DFFF
				b.WriteString(replacement)
				i += 3
				continue
			}
			b.WriteString(s[i : i+3])
			i += 3

		case b1 >= 0xF0 && b1 <= 0xF7:
			if n-i < 4 {
				if b1 > 0xF4 || n-i > 1 && malformed4Prefix(b1, s[i+1]) {
					b.WriteString(replacement)
					i++
					continue
				}
				if n-i > 2 && !continuation(s[i+2]) {
					b.WriteString(replacement)
					i += 2
					continue
				}
				b.WriteString(replacement)
				i = n
				continue
			}
			b2, b3, b4 := s[i+1], s[i+2], s[i+3]
			uc := int(b1&0x07)<<18 | int(b2&0x3F)<<12 | int(b3&0x3F)<<6 | int(b4&0x3F)
			if continuation(b2) && continuation(b3) && continuation(b4) && uc >= 0x10000 && uc <= 0x10FFFF {
				b.WriteString(s[i : i+4])
				i += 4
				continue
			}
			switch {
			case b1 > 0xF4 || malformed4Prefix(b1, b2):
				i++
			case !continuation(b3):
				i += 2
			default:
				i += 3
			}
			b.WriteString(replacement)

		default: // 80..C1, F8..FF: never the first byte of anything
			b.WriteString(replacement)
			i++
		}
	}
	return b.String()
}

// malformed3Prefix is isMalformed3_2: E0 needs A0..BF next, the rest 80..BF.
func malformed3Prefix(b1, b2 byte) bool {
	return b1 == 0xE0 && b2&0xE0 == 0x80 || !continuation(b2)
}

// malformed4Prefix is isMalformed4_2: F0 needs 90..BF next, F4 80..8F, the rest
// 80..BF.
func malformed4Prefix(b1, b2 byte) bool {
	return b1 == 0xF0 && (b2 < 0x90 || b2 > 0xBF) ||
		b1 == 0xF4 && b2&0xF0 != 0x80 ||
		!continuation(b2)
}
