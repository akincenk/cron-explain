// Gen writes the expected results in quartz-2.5.2.txt from the real Quartz
// Scheduler library, so that quartz_test.go checks cron-explain against it.
//
// It reads one Quartz expression per line and prints the expression, a tab,
// and either "ERR" (Quartz refuses it) or up to 10 run times, as Unix
// seconds, after 2027-01-01T00:00:00Z in UTC and before 2056-01-01 (the
// library searches 30 years ahead). To regenerate, with
// quartz-2.5.2.jar from Maven Central (org.quartz-scheduler:quartz:2.5.2):
//
//   javac -cp quartz-2.5.2.jar Gen.java
//   cut -f1 quartz-2.5.2.txt | grep -v '^#' > in.txt
//   java -cp quartz-2.5.2.jar:. Gen < in.txt > out.txt
import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.util.Date;
import java.util.TimeZone;
import org.quartz.CronExpression;

public class Gen {
    public static void main(String[] args) throws Exception {
        long from = 1798761600L; // 2027-01-01T00:00:00Z
        long limit = 2713910400L; // 2056-01-01T00:00:00Z
        BufferedReader in = new BufferedReader(new InputStreamReader(System.in));
        String line;
        while ((line = in.readLine()) != null) {
            StringBuilder out = new StringBuilder(line).append('\t');
            CronExpression c;
            try {
                c = new CronExpression(line);
            } catch (Exception e) {
                System.out.println(out.append("ERR"));
                continue;
            }
            c.setTimeZone(TimeZone.getTimeZone("UTC"));
            Date d = new Date(from * 1000);
            for (int i = 0; i < 10; i++) {
                d = c.getTimeAfter(d);
                if (d == null || d.getTime() / 1000 >= limit) {
                    break;
                }
                out.append(i == 0 ? "" : " ").append(d.getTime() / 1000);
            }
            System.out.println(out);
        }
    }
}
