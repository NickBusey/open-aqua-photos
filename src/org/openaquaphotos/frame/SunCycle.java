package org.openaquaphotos.frame;

import java.util.ArrayList;
import java.util.Calendar;
import java.util.Collections;
import java.util.List;
import java.util.TimeZone;
import org.json.JSONArray;
import org.json.JSONObject;

final class SunCycle {
    static final SunCycle EMPTY = new SunCycle(Collections.emptyList());
    final List<Day> days;

    private SunCycle(List<Day> days) {
        this.days = Collections.unmodifiableList(days);
    }

    static SunCycle parse(JSONObject daily, double latitude, TimeZone zone) {
        if (daily == null) return EMPTY;
        JSONArray starts = daily.optJSONArray("time");
        JSONArray rises = daily.optJSONArray("sunrise");
        JSONArray sets = daily.optJSONArray("sunset");
        if (starts == null || rises == null || sets == null) return EMPTY;
        List<Day> days = new ArrayList<>();
        Calendar date = Calendar.getInstance(zone);
        for (int i = 0; i < starts.length(); i++) {
            long midnight = starts.optLong(i);
            long rise = rises.optLong(i);
            long set = sets.optLong(i);
            if (midnight <= 0 || rise <= 0 || set <= rise) continue;
            date.setTimeInMillis(midnight * 1000);
            long twilight = civilTwilight(date, latitude);
            date.add(Calendar.DATE, 1);
            days.add(new Day(midnight, date.getTimeInMillis() / 1000, rise, set, twilight));
        }
        return new SunCycle(days);
    }

    Day today(long now) {
        for (Day day : days) {
            if (now >= day.start && now < day.end) return day;
        }
        return null;
    }

    String nextEvent(long now) {
        for (Day day : days) {
            if (day.dawn > now) return countdown("Dawn", day.dawn - now);
            if (day.sunrise > now) return countdown("Sunrise", day.sunrise - now);
            if (day.dusk > now) return countdown("Dusk", day.dusk - now);
            if (day.sunset > now) return countdown("Sunset", day.sunset - now);
        }
        return "";
    }

    private static String countdown(String event, long seconds) {
        long minutes = (seconds + 59) / 60;
        long hours = minutes / 60;
        return event + " in " + (hours == 0 ? "" : hours + "h ") + minutes % 60 + "m";
    }

    private static long civilTwilight(Calendar date, double latitude) {
        if (!Double.isFinite(latitude) || Math.abs(latitude) >= 90) return 0;
        double gamma = 2 * Math.PI * (date.get(Calendar.DAY_OF_YEAR) - 1)
                / date.getActualMaximum(Calendar.DAY_OF_YEAR);
        double declination = declination(gamma);
        double lat = Math.toRadians(latitude);
        double offset = Math.sin(lat) * Math.sin(declination);
        double radius = Math.cos(lat) * Math.cos(declination);
        double horizon = Math.acos((Math.cos(Math.toRadians(90.833)) - offset) / radius);
        double civil = Math.acos((Math.cos(Math.toRadians(96)) - offset) / radius);
        double seconds = (civil - horizon) * 86400 / (2 * Math.PI);
        return Double.isFinite(seconds) && seconds > 0 ? Math.round(seconds) : 0;
    }

    // NOAA's fractional-year approximation for solar declination.
    static double declination(double gamma) {
        return 0.006918 - 0.399912 * Math.cos(gamma) + 0.070257 * Math.sin(gamma)
                - 0.006758 * Math.cos(2 * gamma) + 0.000907 * Math.sin(2 * gamma)
                - 0.002697 * Math.cos(3 * gamma) + 0.00148 * Math.sin(3 * gamma);
    }

    static final class Day {
        final long start;
        final long end;
        final long sunrise;
        final long sunset;
        final long dawn;
        final long dusk;

        Day(long start, long end, long sunrise, long sunset, long twilight) {
            this.start = start;
            this.end = end;
            this.sunrise = sunrise;
            this.sunset = sunset;
            dawn = twilight == 0 ? 0 : sunrise - twilight;
            dusk = twilight == 0 ? 0 : sunset + twilight;
        }

        boolean daylight(long now) {
            return now >= sunrise && now < sunset;
        }

        boolean twilight(long now) {
            return dawn > 0 && ((now >= dawn && now < sunrise) || (now >= sunset && now < dusk));
        }
    }
}
