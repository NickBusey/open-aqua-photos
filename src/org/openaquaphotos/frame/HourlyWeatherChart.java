package org.openaquaphotos.frame;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;
import android.view.View;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.List;
import java.util.Locale;

final class HourlyWeatherChart extends View {
    private static final int LABEL = 0xffe3e9dd;
    private static final int GRID = 0x55d5dfda;
    private static final int TEMPERATURE = 0xffffcf78;
    private static final int PRECIPITATION = 0xff8bdafa;
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Path line = new Path();
    private WeatherForecast forecast = WeatherForecast.EMPTY;
    private double low;
    private double high;
    private double peak;
    private boolean precipitationAvailable;
    private String[] tickLabels;
    private final int[] ticks = {0, 6, 12, 18, 23};

    HourlyWeatherChart(Context context) {
        super(context);
    }

    void setForecast(WeatherForecast value) {
        forecast = value;
        low = Double.POSITIVE_INFINITY;
        high = Double.NEGATIVE_INFINITY;
        peak = 0;
        double total = 0;
        precipitationAvailable = false;
        for (WeatherForecast.Hour hour : forecast.hours) {
            if (Double.isFinite(hour.temperature)) {
                low = Math.min(low, hour.temperature);
                high = Math.max(high, hour.temperature);
            }
            if (Double.isFinite(hour.precipitation)) {
                peak = Math.max(peak, hour.precipitation);
                total += hour.precipitation;
                precipitationAvailable = true;
            }
        }
        boolean temperatureAvailable = Double.isFinite(low);
        String temperature = temperatureAvailable ? Math.round(low) + " to " + Math.round(high)
                + forecast.temperatureUnit : "unavailable";
        String precipitation = precipitationAvailable ? amount(total) + " " + forecast.precipitationUnit
                : "unavailable";
        setContentDescription("Next " + forecast.hours.size() + " hours. Temperature " + temperature
                + ". Total precipitation " + precipitation + ".");

        SimpleDateFormat clock = new SimpleDateFormat(
                android.text.format.DateFormat.is24HourFormat(getContext()) ? "HH:mm" : "ha", Locale.getDefault());
        clock.setTimeZone(forecast.timeZone);
        tickLabels = new String[ticks.length];
        for (int i = 0; i < ticks.length && ticks[i] < forecast.hours.size(); i++) {
            tickLabels[i] = clock.format(new Date(forecast.hours.get(ticks[i]).time * 1000));
        }
        invalidate();
    }

    @Override protected void onMeasure(int widthSpec, int heightSpec) {
        setMeasuredDimension(resolveSize(Math.round(dp(292)), widthSpec),
                resolveSize(Math.round(dp(136)), heightSpec));
    }

    @Override protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        List<WeatherForecast.Hour> hours = forecast.hours;
        if (hours.size() < 2) return;
        float left = dp(14);
        float right = getWidth() - dp(14);
        float step = (right - left) / (hours.size() - 1);
        float tempTop = dp(22);
        float tempBottom = dp(59);
        float rainTop = dp(83);
        float rainBottom = dp(114);
        label(canvas, "Temperature " + forecast.temperatureUnit, left, dp(14), TEMPERATURE, Paint.Align.LEFT);
        if (Double.isFinite(low)) {
            String range = Math.round(low) + "–" + Math.round(high) + "°";
            label(canvas, range, right, dp(14), LABEL, Paint.Align.RIGHT);
        }
        label(canvas, "Precipitation " + forecast.precipitationUnit, left, dp(76), PRECIPITATION, Paint.Align.LEFT);
        label(canvas, precipitationAvailable ? "Max " + amount(peak) : "Unavailable",
                right, dp(76), LABEL, Paint.Align.RIGHT);
        paint.setColor(GRID);
        paint.setStrokeWidth(dp(1));
        canvas.drawLine(left, tempBottom, right, tempBottom, paint);
        canvas.drawLine(left, rainBottom, right, rainBottom, paint);

        line.reset();
        boolean continuous = false;
        double range = Math.max(high - low, 2);
        double middle = (low + high) / 2;
        double floor = middle - range / 2;
        float barRadius = Math.min(dp(3.25f), step * .36f);
        paint.setColor(PRECIPITATION);
        for (int i = 0; i < hours.size(); i++) {
            WeatherForecast.Hour hour = hours.get(i);
            float x = left + step * i;
            if (Double.isFinite(hour.temperature)) {
                float y = tempBottom - (float) ((hour.temperature - floor) / range) * (tempBottom - tempTop);
                if (continuous) line.lineTo(x, y);
                else line.moveTo(x, y);
                continuous = true;
            } else {
                continuous = false;
            }
            if (peak > 0 && hour.precipitation > 0) {
                float y = rainBottom - (float) (hour.precipitation / peak) * (rainBottom - rainTop);
                canvas.drawRect(x - barRadius, y, x + barRadius, rainBottom, paint);
            }
        }
        paint.setColor(TEMPERATURE);
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeWidth(dp(2));
        paint.setStrokeJoin(Paint.Join.ROUND);
        canvas.drawPath(line, paint);
        paint.setStyle(Paint.Style.FILL);

        for (int i = 0; i < ticks.length; i++) {
            if (tickLabels[i] == null) break;
            Paint.Align align = i == 0 ? Paint.Align.LEFT : i == ticks.length - 1 ? Paint.Align.RIGHT : Paint.Align.CENTER;
            label(canvas, tickLabels[i], left + step * ticks[i], dp(130), LABEL, align);
        }
    }

    private void label(Canvas canvas, String text, float x, float y, int color, Paint.Align align) {
        paint.setColor(color);
        paint.setTextSize(dp(11));
        paint.setTextAlign(align);
        canvas.drawText(text, x, y, paint);
    }

    private String amount(double value) {
        return String.format(Locale.getDefault(), "in".equals(forecast.precipitationUnit) ? "%.2f" : "%.1f", value);
    }

    private float dp(float size) {
        return size * getResources().getDisplayMetrics().density;
    }
}
