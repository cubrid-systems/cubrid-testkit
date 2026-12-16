// Golden writes the reference reports the Go writer is compared with, through
// CTP's own JUnit classes (CUBRIDQA-1712, cubrid-testtools #798). It is not
// built by go build; regenerate with gen.sh against a CTP checkout.

import com.navercorp.cubridqa.common.junit.JunitCase;
import com.navercorp.cubridqa.common.junit.JunitCase.Result;
import com.navercorp.cubridqa.common.junit.JunitSuite;
import com.navercorp.cubridqa.common.junit.JunitXml;
import java.io.File;

public class Golden {
    static final long START = 1765843200123L; // 2025-12-16T00:00:00.123Z

    public static void main(String[] args) throws Exception {
        File dir = new File(args[0]);

        // A shell run: every kind of result, retries, and text that needs care.
        JunitSuite shell = new JunitSuite("shell", START);
        shell.addProperty("category", "shell");
        shell.addProperty("os", "linux");
        shell.addProperty("cubrid_build", "11.5.0.3297-ce34603");
        shell.addProperty("bits", "64bits");
        shell.addProperty("testcase_branch", " develop ");
        shell.addProperty("empty", "");
        JunitXml x = new JunitXml(new File(dir, "shell.xml"), shell);
        x.add(JunitCase.passed("shell/_01_a/cases/ok.sh", "/r/shell/_01_a/cases/ok.sh", 1234));
        x.add(new JunitCase("shell/_01_a/cases/nok.sh", "/r/shell/_01_a/cases/nok.sh", 5,
                Result.FAILURE, "Test failed", "TestFailure",
                "\nEnvIdentify: EnvId=local\nHostname: h\nline one\r\nhas ]]> inside\u0001 and\ttab\n"));
        x.add(new JunitCase("shell/_01_a/cases/hang.sh", "/r/shell/_01_a/cases/hang.sh", 720000,
                Result.ERROR, "timeout", "Timeout", "\nbody\n"));
        x.add(new JunitCase("shell/_01_a/cases/core.sh", "/r/shell/_01_a/cases/core.sh", 99,
                Result.ERROR, "core file or fatal error found", "CoreDump", null));
        x.add(JunitCase.skipped("shell/_02_b/cases/skip.sh", "/r/shell/_02_b/cases/skip.sh", "Skipped by macro"));
        x.add(new JunitCase("shell/_02_b/cases/odd.sh", "/r/shell/_02_b/cases/odd.sh", 0,
                Result.ERROR, "Unknown test status", "UnknownStatus", null));
        JunitCase flaky = JunitCase.passed("shell/_03_c/cases/flaky.sh", "/r/shell/_03_c/cases/flaky.sh", 10);
        flaky.addRerun(new JunitCase("shell/_03_c/cases/flaky.sh", "/r/shell/_03_c/cases/flaky.sh", 11,
                Result.FAILURE, "Test failed", "TestFailure", "first try"));
        flaky.addRerun(new JunitCase("shell/_03_c/cases/flaky.sh", "/r/shell/_03_c/cases/flaky.sh", 12,
                Result.ERROR, "timeout", "Timeout", ""));
        x.add(flaky);
        JunitCase broken = new JunitCase("shell/_03_c/cases/broken.sh", "/r/shell/_03_c/cases/broken.sh", 20,
                Result.FAILURE, "Test failed", "TestFailure", "last try");
        broken.addRerun(new JunitCase("shell/_03_c/cases/broken.sh", "/r/shell/_03_c/cases/broken.sh", 21,
                Result.FAILURE, "Test failed", "TestFailure", "first try"));
        x.add(broken);
        x.add(JunitCase.passed("noslash.sh", "a&b<c>d\"e'f\tg\nh.sh", 1));
        shell.setMillis(3723004);
        x.close();

        // An sql run, as JunitXmlWriter builds it.
        JunitSuite sql = new JunitSuite("linux_sql_64bit_release", START);
        sql.setMillis(42);
        sql.addProperty("category", "sql");
        sql.addProperty("os", "linux");
        sql.addProperty("bits", "64bit");
        sql.addProperty("build_type", "release");
        sql.addProperty("cubrid_build", "11.5.0.3297");
        x = new JunitXml(new File(dir, "sql.xml"), sql);
        x.add(JunitCase.passed("sql/_01/cases/a.sql", "cubrid-testcases/sql/_01/cases/a.sql", 7));
        x.add(new JunitCase("sql/_01/cases/b.sql", "cubrid-testcases/sql/_01/cases/b.sql", 8,
                Result.FAILURE, "unexpected result", "UnexpectedResult", "[Query]\nselect 1;\n[Diff]\n-1\n+2\n"));
        x.add(new JunitCase("sql/_01/cases/c.sql", "cubrid-testcases/sql/_01/cases/c.sql", 9,
                Result.ERROR, "core file found", "CoreDump", "core"));
        x.add(JunitCase.skipped("sql/_01/cases/d.sql", "cubrid-testcases/sql/_01/cases/d.sql", "no answer file"));
        x.close();

        // A run with no cases.
        JunitSuite empty = new JunitSuite("medium", START);
        x = new JunitXml(new File(dir, "empty.xml"), empty);
        x.close();
    }
}
