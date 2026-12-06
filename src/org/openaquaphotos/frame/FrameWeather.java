package org.openaquaphotos.frame;

import android.os.Handler;
import android.os.SystemClock;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.URLEncoder;
import java.net.URL;
import java.util.Locale;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.function.Consumer;
import javax.net.ssl.HttpsURLConnection;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

final class FrameWeather {
    private static final long REFRESH = 20 * 60 * 1000L;
    private static final long RETRY = 5 * 60 * 1000L;
    private static final long MAX_AGE = 90 * 60 * 1000L;

    private final Handler handler;
    private final Consumer<WeatherForecast> display;
    private final ExecutorService worker = Executors.newSingleThreadExecutor();
    private final Runnable refresh = this::request;
    private String location = "";
    private boolean enabled;
    private boolean daily;
    private boolean hourly;
    private int generation;
    private long updated;
    private String resolvedLocation = "";
    private JSONObject coordinates;

    FrameWeather(Handler handler, Consumer<WeatherForecast> display) {
        this.handler = handler;
        this.display = display;
    }

    void configure(boolean enabled, String location, boolean daily, boolean hourly) {
        if (this.enabled == enabled && this.location.equals(location) && this.daily == daily
                && this.hourly == hourly) return;
        if (!this.location.equals(location)) {
            updated = 0;
            display.accept(WeatherForecast.EMPTY);
        }
        this.enabled = enabled;
        this.location = location;
        this.daily = daily;
        this.hourly = hourly;
        generation++;
        handler.removeCallbacks(refresh);
        if (enabled && !location.isEmpty()) request();
    }

    void close() {
        configure(false, "", false, false);
        worker.shutdownNow();
    }

    private void request() {
        final String requested = location;
        final int ticket = generation;
        final boolean wantDaily = daily;
        final boolean wantHourly = hourly;
        worker.execute(() -> {
            WeatherForecast result = fetch(requested, wantDaily, wantHourly);
            handler.post(() -> {
                if (ticket != generation || !enabled) return;
                long now = SystemClock.elapsedRealtime();
                if (result != WeatherForecast.EMPTY) {
                    updated = now;
                    display.accept(result);
                } else if (updated == 0 || now - updated > MAX_AGE) {
                    display.accept(WeatherForecast.EMPTY);
                }
                handler.postDelayed(refresh, result == WeatherForecast.EMPTY ? RETRY : REFRESH);
            });
        });
    }

    private WeatherForecast fetch(String place, boolean daily, boolean hourly) {
        try {
            if (!place.equals(resolvedLocation)) {
                JSONObject matches = read("https://geocoding-api.open-meteo.com/v1/search?count=1&name="
                        + URLEncoder.encode(place, "UTF-8"));
                JSONArray results = matches.optJSONArray("results");
                if (results == null || results.length() == 0) return WeatherForecast.EMPTY;
                coordinates = results.getJSONObject(0);
                resolvedLocation = place;
            }
            double latitude = coordinates.getDouble("latitude");
            double longitude = coordinates.getDouble("longitude");
            boolean fahrenheit = "US".equals(Locale.getDefault().getCountry());
            String units = fahrenheit ? "fahrenheit" : "celsius";
            String address = "https://api.open-meteo.com/v1/forecast?latitude=" + latitude
                    + "&longitude=" + longitude + "&temperature_unit=" + units
                    + "&timezone=auto&timeformat=unixtime&current=temperature_2m,weather_code,is_day"
                    + "&daily=sunrise,sunset";
            if (daily) address += ",weather_code,temperature_2m_max,temperature_2m_min";
            if (hourly) {
                address += "&hourly=temperature_2m,precipitation&precipitation_unit="
                        + (fahrenheit ? "inch" : "mm");
            }
            address += "&forecast_days=" + (daily ? 4 : 2);
            return WeatherForecast.parse(read(address), fahrenheit, daily, latitude, longitude,
                    System.currentTimeMillis() / 1000);
        } catch (IOException | JSONException | RuntimeException ignored) {
            return WeatherForecast.EMPTY;
        }
    }

    private static JSONObject read(String address) throws IOException, JSONException {
        HttpsURLConnection request = (HttpsURLConnection) new URL(address).openConnection();
        request.setInstanceFollowRedirects(false);
        request.setConnectTimeout(5000);
        request.setReadTimeout(5000);
        try (InputStream input = request.getInputStream(); ByteArrayOutputStream body = new ByteArrayOutputStream()) {
            byte[] chunk = new byte[4096];
            int count;
            while ((count = input.read(chunk)) != -1) {
                if (body.size() + count > 65536) throw new IOException("Weather response too large");
                body.write(chunk, 0, count);
            }
            return new JSONObject(body.toString("UTF-8"));
        } finally {
            request.disconnect();
        }
    }

}
