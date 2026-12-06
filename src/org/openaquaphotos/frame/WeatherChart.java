package org.openaquaphotos.frame;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;
import android.view.View;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;
import java.util.StringJoiner;

final class WeatherChart extends View {
    private static final long HOUR = 3600;
    private static final int LABEL = 0xffe3e9dd;
    private static final int GRID = 0x46d5dfda;
    private static final int TEMPERATURE = 0xffff686e;
    private static final int PRECIPITATION = 0xff8bdafa;
    private static final int SUNLIGHT = 0xffffcf78;
    private static final int NIGHT = 0xff9aaec5;

    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Path line = new Path();
    private final String[] ticks = new String[5];
    private WeatherForecast forecast = WeatherForecast.EMPTY;
    private SunCycle.Day today;
    private long now;
    private long start;
    private long end;
    private boolean hourly;
    private boolean solar;
    private String sunrise = "";
    private String sunset = "";
    private String countdown = "";
    private double low;
    private double high;
    private double peak;
    private String tempLabel = "";
    private String precipLabel = "";

    WeatherChart(Context context) {
        super(context);
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_YES);
        setVisibility(GONE);
    }

    void update(WeatherForecast forecast, long now, boolean showHourly) {
        this.forecast = forecast;
        this.now = now;
        today = forecast.sunCycle.today(now);
        boolean hadHourly = hourly;
        boolean hadSolar = solar;
        int hours = forecast.hours.size();
        hourly = showHourly && hours > 1;
        if (!hourly && today == null) {
            solar = false;
            setVisibility(GONE);
            return;
        }
        start = hourly ? forecast.hours.get(0).time - HOUR : today.start;
        end = hourly ? forecast.hours.get(hours - 1).time : today.end;

        boolean use24Hours = android.text.format.DateFormat.is24HourFormat(getContext());
        SimpleDateFormat axis = new SimpleDateFormat(use24Hours ? "HH:mm" : "ha", Locale.getDefault());
        axis.setTimeZone(forecast.timeZone);
        for (int i = 0; i < ticks.length; i++) {
            long time = start + (end - start) * i / (ticks.length - 1);
            ticks[i] = axis.format(new Date(time * 1000));
        }
        updateSunLabels(use24Hours);
        StringJoiner description = new StringJoiner(". ");
        if (hourly) description.add(updateHourlyLabels(hours));
        if (!sunrise.isEmpty()) description.add(sunrise);
        if (!sunset.isEmpty()) description.add(sunset);
        if (!countdown.isEmpty()) description.add(countdown);
        setContentDescription(description.toString());
        setVisibility(VISIBLE);
        if (hadHourly != hourly || hadSolar != solar) requestLayout();
        invalidate();
    }

    private void updateSunLabels(boolean use24Hours) {
        long rise = 0;
        long set = 0;
        for (SunCycle.Day day : forecast.sunCycle.days) {
            if (rise == 0 && day.sunrise >= start && day.sunrise <= end) rise = day.sunrise;
            if (set == 0 && day.sunset >= start && day.sunset <= end) set = day.sunset;
        }
        SimpleDateFormat clock = new SimpleDateFormat(use24Hours ? "HH:mm" : "h:mm a", Locale.getDefault());
        clock.setTimeZone(forecast.timeZone);
        sunrise = rise == 0 ? "" : "Sunrise " + clock.format(new Date(rise * 1000));
        sunset = set == 0 ? "" : "Sunset " + clock.format(new Date(set * 1000));
        countdown = forecast.sunCycle.nextEvent(now);
        solar = today != null || rise != 0 || set != 0;
    }

    private String updateHourlyLabels(int hours) {
        low = Double.POSITIVE_INFINITY;
        high = Double.NEGATIVE_INFINITY;
        peak = 0;
        double total = 0;
        boolean precipAvailable = false;
        for (WeatherForecast.Hour hour : forecast.hours) {
            if (Double.isFinite(hour.temperature)) {
                low = Math.min(low, hour.temperature);
                high = Math.max(high, hour.temperature);
            }
            if (Double.isFinite(hour.precipitation)) {
                precipAvailable = true;
                peak = Math.max(peak, hour.precipitation);
                total += hour.precipitation;
            }
        }
        String range = Math.round(low) + "–" + Math.round(high) + forecast.temperatureUnit;
        tempLabel = Double.isFinite(low) ? "Temp " + range : "Temp unavailable";
        precipLabel = precipAvailable ? "Precip max " + amount(peak) : "Precip unavailable";
        return "Next " + hours + " hours. Temperature "
                + (Double.isFinite(low) ? range : "unavailable") + ". Total precipitation "
                + (precipAvailable ? amount(total) : "unavailable");
    }

    @Override protected void onMeasure(int widthSpec, int heightSpec) {
        int height = plotBottom() + 19 + (solar ? 34 : 0);
        setMeasuredDimension(resolveSize(Math.round(dp(292)), widthSpec),
                resolveSize(Math.round(dp(height)), heightSpec));
    }

    @Override protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        if (start >= end) return;
        float left = dp(8);
        float right = getWidth() - dp(8);
        float top = dp(hourly ? 19 : 6);
        float bottom = dp(plotBottom());
        float horizon = top + (bottom - top) * .62f;
        if (hourly) {
            label(canvas, tempLabel, left, dp(13), TEMPERATURE, Paint.Align.LEFT);
            label(canvas, precipLabel, right, dp(13), PRECIPITATION, Paint.Align.RIGHT);
        }

        canvas.save();
        canvas.clipRect(left, top, right, bottom);
        if (solar) {
            for (SunCycle.Day day : forecast.sunCycle.days) {
                if (day.end <= start || day.start >= end) continue;
                shade(canvas, day.sunrise, day.sunset, left, right, top, bottom, 0x13ffc779);
                if (day.dawn > 0) {
                    shade(canvas, day.dawn, day.sunrise, left, right, top, bottom, 0x30ffc779);
                    shade(canvas, day.sunset, day.dusk, left, right, top, bottom, 0x30ffc779);
                }
            }
            paint.setColor(GRID);
            paint.setStrokeWidth(dp(1));
            canvas.drawLine(left, horizon, right, horizon, paint);
        }
        if (hourly) drawPrecipitation(canvas, left, right, bottom);
        if (solar) {
            for (SunCycle.Day day : forecast.sunCycle.days) {
                if (day.end <= start || day.start >= end) continue;
                sunCurve(canvas, day.start, day.sunrise, day, left, right, horizon, NIGHT);
                sunCurve(canvas, day.sunrise, day.sunset, day, left, right, horizon, SUNLIGHT);
                sunCurve(canvas, day.sunset, day.end, day, left, right, horizon, NIGHT);
            }
        }
        if (hourly) drawTemperature(canvas, left, right, top, bottom);
        if (today != null && now >= start && now <= end) {
            float marker = x(now, left, right);
            paint.setColor(0x99f3f4ee);
            paint.setStrokeWidth(dp(1));
            canvas.drawLine(marker, top, marker, bottom, paint);
            paint.setColor(today.daylight(now) || today.twilight(now) ? SUNLIGHT : NIGHT);
            canvas.drawCircle(marker, sunY(today, now, horizon), dp(3.5f), paint);
        }
        canvas.restore();

        paint.setColor(GRID);
        paint.setStrokeWidth(dp(1));
        canvas.drawLine(left, bottom, right, bottom, paint);
        for (int i = 0; i < ticks.length; i++) {
            float tick = left + (right - left) * i / (ticks.length - 1);
            Paint.Align align = i == 0 ? Paint.Align.LEFT
                    : i == ticks.length - 1 ? Paint.Align.RIGHT : Paint.Align.CENTER;
            label(canvas, ticks[i], tick, bottom + dp(14), LABEL, align);
        }
        if (solar) {
            label(canvas, sunrise, left, bottom + dp(32), LABEL, Paint.Align.LEFT);
            label(canvas, sunset, right, bottom + dp(32), LABEL, Paint.Align.RIGHT);
            label(canvas, countdown, (left + right) / 2, bottom + dp(48), SUNLIGHT, Paint.Align.CENTER);
        }
    }

    private void drawPrecipitation(Canvas canvas, float left, float right, float bottom) {
        if (peak <= 0) return;
        paint.setColor(0xbd8bdafa);
        for (WeatherForecast.Hour hour : forecast.hours) {
            if (!(hour.precipitation > 0)) continue;
            // The precipitation total belongs to the hour ending at this timestamp.
            float from = x(hour.time - HOUR, left, right);
            float to = x(hour.time, left, right);
            float height = (float) (hour.precipitation / peak) * dp(35);
            canvas.drawRect(from + dp(1.4f), bottom - height, to - dp(1.4f), bottom, paint);
        }
    }

    private void drawTemperature(Canvas canvas, float left, float right, float top, float bottom) {
        if (!Double.isFinite(low)) return;
        double range = Math.max(high - low, 2);
        double floor = (low + high - range) / 2;
        line.reset();
        long previous = 0;
        for (WeatherForecast.Hour hour : forecast.hours) {
            if (!Double.isFinite(hour.temperature)) continue;
            float proportion = (float) ((hour.temperature - floor) / range);
            float y = bottom - dp(8) - proportion * (bottom - top - dp(16));
            if (previous != 0 && hour.time - previous == HOUR) line.lineTo(x(hour.time, left, right), y);
            else line.moveTo(x(hour.time, left, right), y);
            previous = hour.time;
        }
        stroke(canvas, TEMPERATURE, 2.5f);
    }

    private void shade(Canvas canvas, long from, long to, float left, float right, float top,
                       float bottom, int color) {
        paint.setColor(color);
        canvas.drawRect(x(from, left, right), top, x(to, left, right), bottom, paint);
    }

    private void sunCurve(Canvas canvas, long from, long to, SunCycle.Day day, float left,
                          float right, float horizon, int color) {
        long first = Math.max(from, start);
        long last = Math.min(to, end);
        if (last <= first) return;
        line.reset();
        line.moveTo(x(first, left, right), sunY(day, first, horizon));
        for (int i = 1; i <= 24; i++) {
            long time = first + (last - first) * i / 24;
            line.lineTo(x(time, left, right), sunY(day, time, horizon));
        }
        stroke(canvas, color, 1.8f);
    }

    private float sunY(SunCycle.Day day, long time, float horizon) {
        if (time < day.sunrise) {
            double elapsed = (time - day.start) / (double) (day.sunrise - day.start);
            return horizon + dp(14) * (float) Math.cos(Math.PI / 2 * elapsed);
        }
        if (time > day.sunset) {
            double elapsed = (time - day.sunset) / (double) (day.end - day.sunset);
            return horizon + dp(14) * (float) Math.sin(Math.PI / 2 * elapsed);
        }
        double daylight = (time - day.sunrise) / (double) (day.sunset - day.sunrise);
        return horizon - dp(26) * (float) Math.sin(Math.PI * daylight);
    }

    private void stroke(Canvas canvas, int color, float width) {
        paint.setColor(color);
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeWidth(dp(width));
        paint.setStrokeJoin(Paint.Join.ROUND);
        canvas.drawPath(line, paint);
        paint.setStyle(Paint.Style.FILL);
    }

    private float x(long time, float left, float right) {
        return left + (right - left) * (time - start) / (end - start);
    }

    private int plotBottom() {
        return hourly ? 94 : 61;
    }

    private void label(Canvas canvas, String text, float x, float y, int color, Paint.Align align) {
        paint.setColor(color);
        paint.setTextSize(dp(11));
        paint.setTextAlign(align);
        canvas.drawText(text, x, y, paint);
    }

    private String amount(double value) {
        return String.format(Locale.getDefault(), "in".equals(forecast.precipitationUnit)
                ? "%.2f in" : "%.1f mm", value);
    }

    private float dp(float size) {
        return size * getResources().getDisplayMetrics().density;
    }
}
