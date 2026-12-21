import java.io.*;
import java.util.Arrays;

// Reads vectors, one per line: hex bytes, or "<n>a:<hex>" for n bytes of 'a'
// followed by them. Prints each as
//
//   <input> TAB <local> TAB <ssh>
//
// local: what CTP's LocalInvoker and SSHConnect.extractOutput make of the bytes
//        (InputStreamReader, BufferedReader.readLine, each line + "\n", trim);
// ssh:   what CTP's SSH path makes of them (decoded at once, then trim).
// Both decode as UTF-8, which is the JVM's default charset under a UTF-8 locale
// and what CTP ran with on the gate's host; it is named here so that the
// vectors do not depend on the locale this runs in. An output that begins with
// the input's n bytes of 'a' is written with the same "<n>a:" prefix.
public class Vec {
    static byte[] unhex(String h) {
        byte[] b = new byte[h.length() / 2];
        for (int i = 0; i < b.length; i++) b[i] = (byte) Integer.parseInt(h.substring(2 * i, 2 * i + 2), 16);
        return b;
    }
    static String hex(byte[] b, int from) {
        StringBuilder s = new StringBuilder();
        for (int i = from; i < b.length; i++) s.append(String.format("%02x", b[i] & 0xff));
        return s.toString();
    }
    static String enc(byte[] out, int n) {
        if (n > 0 && out.length >= n) {
            boolean all = true;
            for (int i = 0; i < n; i++) if (out[i] != 'a') { all = false; break; }
            if (all) return n + "a:" + hex(out, n);
        }
        return hex(out, 0);
    }
    public static void main(String[] args) throws Exception {
        BufferedReader in = new BufferedReader(new InputStreamReader(System.in, "US-ASCII"));
        String v;
        while ((v = in.readLine()) != null) {
            if (v.isEmpty() || v.startsWith("#")) continue;
            int n = 0;
            String h = v;
            int c = v.indexOf("a:");
            if (c > 0) { n = Integer.parseInt(v.substring(0, c)); h = v.substring(c + 2); }
            byte[] tail = unhex(h);
            byte[] b = new byte[n + tail.length];
            Arrays.fill(b, 0, n, (byte) 'a');
            System.arraycopy(tail, 0, b, n, tail.length);

            BufferedReader br = new BufferedReader(new InputStreamReader(new ByteArrayInputStream(b), "UTF-8"));
            StringBuilder sb = new StringBuilder();
            String line;
            while ((line = br.readLine()) != null) sb.append(line).append("\n");
            byte[] local = sb.toString().trim().getBytes("UTF-8");
            byte[] ssh = new String(b, "UTF-8").trim().getBytes("UTF-8");
            System.out.println(v + "\t" + enc(local, n) + "\t" + enc(ssh, n));
        }
    }
}
