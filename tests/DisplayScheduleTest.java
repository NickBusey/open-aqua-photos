package org.openaquaphotos.frame;

import java.time.LocalDateTime;
import java.time.ZoneId;
import java.util.TimeZone;

// From the project root with JDK 17 and ANDROID_JAR set:
// javac --release 8 -cp "$ANDROID_JAR" -d build/tests src/org/openaquaphotos/frame/{DisplaySchedule,SunCycle}.java tests/DisplayScheduleTest.java
// java -cp build/tests org.openaquaphotos.frame.DisplayScheduleTest
public final class DisplayScheduleTest {
    private static long local(String value) {
        return LocalDateTime.parse(value).atZone(ZoneId.systemDefault()).toInstant().toEpochMilli();
    }

    private static void check(String off, String now, String wake, boolean expected) {
        if (DisplaySchedule.crossedWake(local(off), local(now), DisplaySchedule.parse(wake)) != expected) {
            throw new AssertionError(off + " to " + now + ", wake " + wake);
        }
    }

    public static void main(String[] args) {
        TimeZone.setDefault(TimeZone.getTimeZone("America/Denver"));
        String evening = "2026-12-15T20:01:21";
        check(evening, "2026-12-16T05:59:59", "06:00", false);
        check(evening, "2026-12-16T06:00", "06:00", true);
        check(evening, "2026-12-16T08:08", "06:00", true);
        check("2026-12-16T05:59:59", "2026-12-16T06:00", "06:00", true);
        check("2026-12-16T06:00", "2026-12-16T08:08", "06:00", false);
        check(evening, "2026-12-16T08:08", "09:00", false);
        check(evening, "2026-12-16T00:00", "00:00", true);
        check("2026-12-31T22:00", "2027-01-02T04:00", "06:00", true);
        check("2026-03-07T22:00", "2026-03-08T06:00", "06:00", true);
        check("2026-03-07T22:00", "2026-03-08T03:00", "02:30", true);
        check("2026-10-31T22:00", "2026-11-01T05:59", "06:00", false);
        check("2026-10-31T22:00", "2026-11-01T06:00", "06:00", true);
        if (DisplaySchedule.phase(local("2026-12-16T06:00"), 1260, 360, 39.74, -104.99)
                != DisplaySchedule.DIM) throw new AssertionError("Wake before sunrise should be dim");
        System.out.println("Display schedule checks passed");
    }
}
