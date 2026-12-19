package org.openaquaphotos.frame;

import java.util.Calendar;
import java.util.Locale;
import java.util.TimeZone;

final class DisplaySchedule {
    static final int FULL = 0;
    static final int DIM = 1;
    static final int OFF = 2;
    static final int DEFAULT_OFF = 21 * 60;
    static final int DEFAULT_ON = 6 * 60;
    static final int DEFAULT_DIM_PERCENT = 20;

    private DisplaySchedule() {}

    // Compare local days starting at the configured wake time. A delayed tick or a
    // paused activity can skip the entire sleep interval, including the wake minute.
    static boolean crossedWake(long since, long now, int onMinute) {
        TimeZone zone = TimeZone.getDefault();
        return wakeDay(now, zone, onMinute) > wakeDay(since, zone, onMinute);
    }

    private static long wakeDay(long time, TimeZone zone, int onMinute) {
        // Use each instant's own UTC offset so the wake stays local across DST.
        return Math.floorDiv(time + zone.getOffset(time) - onMinute * 60_000L, 86_400_000L);
    }

    // The screen is off from offMinute until onMinute, which may cross midnight. While it is
    // on, it dims whenever the sun is down at the given coordinates.
    static int phase(long now, int offMinute, int onMinute, double latitude, double longitude) {
        Calendar local = Calendar.getInstance();
        local.setTimeInMillis(now);
        int minute = local.get(Calendar.HOUR_OF_DAY) * 60 + local.get(Calendar.MINUTE);
        boolean off = offMinute <= onMinute ? minute >= offMinute && minute < onMinute
                : minute >= offMinute || minute < onMinute;
        if (off) return OFF;
        return sunUp(now, latitude, longitude) ? FULL : DIM;
    }

    // Without a known location the frame stays at full brightness while it is on.
    static boolean sunUp(long now, double latitude, double longitude) {
        if (!Double.isFinite(latitude) || !Double.isFinite(longitude)) return true;
        Calendar utc = Calendar.getInstance(TimeZone.getTimeZone("UTC"));
        utc.setTimeInMillis(now);
        double hours = utc.get(Calendar.HOUR_OF_DAY) + utc.get(Calendar.MINUTE) / 60.0
                + utc.get(Calendar.SECOND) / 3600.0;
        double gamma = 2 * Math.PI * (utc.get(Calendar.DAY_OF_YEAR) - 1 + (hours - 12) / 24)
                / utc.getActualMaximum(Calendar.DAY_OF_YEAR);
        // NOAA's equation of time, in minutes, and the solar hour angle.
        double equation = 229.18 * (0.000075 + 0.001868 * Math.cos(gamma) - 0.032077 * Math.sin(gamma)
                - 0.014615 * Math.cos(2 * gamma) - 0.040849 * Math.sin(2 * gamma));
        double hourAngle = Math.toRadians((hours * 60 + equation + 4 * longitude) / 4 - 180);
        double declination = SunCycle.declination(gamma);
        double lat = Math.toRadians(latitude);
        double cosZenith = Math.sin(lat) * Math.sin(declination)
                + Math.cos(lat) * Math.cos(declination) * Math.cos(hourAngle);
        // Sunrise and sunset are when the sun's upper edge crosses the refracted horizon.
        return cosZenith > Math.cos(Math.toRadians(90.833));
    }

    static String format(int minute) {
        return String.format(Locale.US, "%02d:%02d", minute / 60, minute % 60);
    }

    static int parse(String value) {
        if (value == null || !value.matches("([01][0-9]|2[0-3]):[0-5][0-9]")) {
            throw new IllegalArgumentException("Enter schedule times as HH:MM.");
        }
        return Integer.parseInt(value.substring(0, 2)) * 60 + Integer.parseInt(value.substring(3));
    }
}
