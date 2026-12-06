package org.openaquaphotos.frame;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.TimeZone;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

final class WeatherForecast {
    static final WeatherForecast EMPTY = new WeatherForecast("", "", "", TimeZone.getDefault(),
            Collections.emptyList(), Collections.emptyList(), SunCycle.EMPTY, -1, false, Double.NaN, Double.NaN);

    final String current;
    final String temperatureUnit;
    final String precipitationUnit;
    final TimeZone timeZone;
    final List<Day> days;
    final List<Hour> hours;
    final SunCycle sunCycle;
    final int code;
    final boolean daylight;
    final double latitude;
    final double longitude;

    private WeatherForecast(String current, String temperatureUnit, String precipitationUnit,
                            TimeZone timeZone, List<Day> days, List<Hour> hours,
                            SunCycle sunCycle, int code, boolean daylight,
                            double latitude, double longitude) {
        this.current = current;
        this.temperatureUnit = temperatureUnit;
        this.precipitationUnit = precipitationUnit;
        this.timeZone = timeZone;
        this.days = days;
        this.hours = hours;
        this.sunCycle = sunCycle;
        this.code = code;
        this.daylight = daylight;
        this.latitude = latitude;
        this.longitude = longitude;
    }

    static WeatherForecast parse(JSONObject reply, boolean fahrenheit, boolean includeDays,
                                 double latitude, double longitude, long now) throws JSONException {
        JSONObject current = reply.getJSONObject("current");
        double temperature = current.getDouble("temperature_2m");
        if (!Double.isFinite(temperature)) return EMPTY;
        String unit = fahrenheit ? "°F" : "°C";
        int code = current.optInt("weather_code", -1);
        String conditions = conditions(code);
        String summary = Math.round(temperature) + unit + (conditions.isEmpty() ? "" : "  ·  " + conditions);
        TimeZone zone = TimeZone.getTimeZone(reply.optString("timezone", "GMT"));
        JSONObject daily = reply.optJSONObject("daily");
        return new WeatherForecast(summary, unit, fahrenheit ? "in" : "mm", zone,
                includeDays ? readDays(daily) : Collections.emptyList(),
                readHours(reply.optJSONObject("hourly"), Math.max(now, current.optLong("time", now))),
                SunCycle.parse(daily, latitude, zone), code, current.optInt("is_day") == 1,
                latitude, longitude);
    }

    private static List<Day> readDays(JSONObject daily) {
        if (daily == null) return Collections.emptyList();
        JSONArray times = daily.optJSONArray("time");
        JSONArray high = daily.optJSONArray("temperature_2m_max");
        JSONArray low = daily.optJSONArray("temperature_2m_min");
        JSONArray codes = daily.optJSONArray("weather_code");
        if (times == null || high == null || low == null || codes == null) return Collections.emptyList();
        List<Day> days = new ArrayList<>(3);
        for (int i = 1; i < times.length() && i <= 3; i++) {
            long time = times.optLong(i);
            double max = high.optDouble(i);
            double min = low.optDouble(i);
            if (time > 0 && Double.isFinite(max) && Double.isFinite(min)) {
                days.add(new Day(time, max, min, codes.optInt(i, -1)));
            }
        }
        return days;
    }

    private static List<Hour> readHours(JSONObject hourly, long now) {
        if (hourly == null) return Collections.emptyList();
        JSONArray times = hourly.optJSONArray("time");
        JSONArray temperature = hourly.optJSONArray("temperature_2m");
        JSONArray precipitation = hourly.optJSONArray("precipitation");
        if (times == null || temperature == null || precipitation == null) return Collections.emptyList();
        List<Hour> hours = new ArrayList<>(24);
        for (int i = 0; i < times.length() && hours.size() < 24; i++) {
            long time = times.optLong(i);
            if (time > now) {
                hours.add(new Hour(time, temperature.optDouble(i), precipitation.optDouble(i)));
            }
        }
        return hours;
    }

    static String conditions(int code) {
        switch (code) {
            case 0: case 1: return "Clear";
            case 2: return "Partly cloudy";
            case 3: return "Overcast";
            case 45: case 48: return "Fog";
            case 51: case 53: case 55: return "Drizzle";
            case 56: case 57: case 66: case 67: return "Freezing rain";
            case 61: case 63: case 65: case 80: case 81: case 82: return "Rain";
            case 71: case 73: case 75: case 77: case 85: case 86: return "Snow";
            case 95: case 96: case 97: case 99: return "Thunderstorms";
            default: return "";
        }
    }

    static final class Day {
        final long time;
        final double high;
        final double low;
        final int code;

        Day(long time, double high, double low, int code) {
            this.time = time;
            this.high = high;
            this.low = low;
            this.code = code;
        }
    }

    static final class Hour {
        final long time;
        final double temperature;
        final double precipitation;

        Hour(long time, double temperature, double precipitation) {
            this.time = time;
            this.temperature = temperature;
            this.precipitation = precipitation;
        }
    }
}
