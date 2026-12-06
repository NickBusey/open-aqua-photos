package org.openaquaphotos.frame;

import android.content.Context;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextClock;
import android.widget.TextView;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;

final class PhotoInfoOverlay extends LinearLayout {
    private static final long AUTO_SHRINK_DELAY = 30_000L;
    private final LinearLayout details;
    private final TextView weather;
    private final WeatherChart chart;
    private final WeatherBackdrop backdrop;
    private final LinearLayout days;
    private final TextView uploader;
    private final TextView taken;
    private final TextView location;
    private WeatherForecast forecast = WeatherForecast.EMPTY;
    private boolean showDaily;
    private boolean showHourly;
    private boolean clockOnly;
    private boolean autoShrink;
    private boolean visible;
    private final Runnable skyTick = this::updateSky;
    private final Runnable shrink = () -> setClockOnly(true);

    PhotoInfoOverlay(Context context) {
        super(context);
        setOrientation(VERTICAL);
        setGravity(Gravity.END);
        setPadding(dp(15), dp(8), dp(15), dp(11));
        backdrop = new WeatherBackdrop(dp(14));
        setBackground(backdrop);

        TextClock time = new TextClock(context);
        time.setTextColor(0xfff1f2e9);
        time.setTextSize(30);
        time.setGravity(Gravity.END);
        time.setIncludeFontPadding(false);
        addView(time);
        details = new LinearLayout(context);
        details.setOrientation(VERTICAL);
        details.setGravity(Gravity.END);
        addView(details);
        weather = row(16);
        chart = new WeatherChart(context);
        details.addView(chart, new LayoutParams(dp(292), LayoutParams.WRAP_CONTENT));
        days = new LinearLayout(context);
        days.setPadding(0, dp(8), 0, dp(4));
        details.addView(days, new LayoutParams(dp(292), LayoutParams.WRAP_CONTENT));
        days.setVisibility(GONE);
        uploader = row(14);
        taken = row(14);
        location = row(14);
    }

    void setWeather(WeatherForecast value) {
        forecast = value;
        setRow(weather, value.current);
        updateForecast();
        updateSky();
    }

    boolean isClockOnly() {
        return clockOnly;
    }

    void setClockOnly(boolean clockOnly) {
        this.clockOnly = clockOnly;
        details.setVisibility(clockOnly ? GONE : VISIBLE);
        setContentDescription(clockOnly ? "Show full photo information" : "Show clock only");
        updateSky();
        scheduleAutoShrink();
    }

    void setAutoShrink(boolean enabled) {
        if (autoShrink == enabled) return;
        autoShrink = enabled;
        scheduleAutoShrink();
    }

    @Override public void onVisibilityAggregated(boolean isVisible) {
        super.onVisibilityAggregated(isVisible);
        if (visible == isVisible) return;
        visible = isVisible;
        scheduleAutoShrink();
    }

    private void scheduleAutoShrink() {
        removeCallbacks(shrink);
        if (autoShrink && visible && !clockOnly) postDelayed(shrink, AUTO_SHRINK_DELAY);
    }

    @Override protected void onAttachedToWindow() {
        super.onAttachedToWindow();
        updateSky();
    }

    @Override protected void onDetachedFromWindow() {
        removeCallbacks(skyTick);
        removeCallbacks(shrink);
        visible = false;
        super.onDetachedFromWindow();
    }

    private void updateSky() {
        removeCallbacks(skyTick);
        boolean showSky = !clockOnly && !forecast.current.isEmpty();
        if (!showSky) {
            backdrop.setScene(-1, false, false, false);
            chart.setVisibility(GONE);
            return;
        }
        long nowMillis = System.currentTimeMillis();
        long now = nowMillis / 1000;
        SunCycle.Day today = forecast.sunCycle.today(now);
        boolean daylight = today == null ? forecast.daylight : today.daylight(now);
        backdrop.setScene(forecast.code, daylight, today != null && today.twilight(now), true);
        chart.update(forecast, now, showHourly);
        if (isAttachedToWindow()) postDelayed(skyTick, 60000 - nowMillis % 60000);
    }

    void setForecastOptions(boolean daily, boolean hourly) {
        if (daily == showDaily && hourly == showHourly) return;
        showDaily = daily;
        showHourly = hourly;
        updateForecast();
        updateSky();
    }

    private void updateForecast() {
        days.removeAllViews();
        days.setVisibility(showDaily && !forecast.days.isEmpty() ? VISIBLE : GONE);
        if (days.getVisibility() == VISIBLE) {
            SimpleDateFormat weekday = new SimpleDateFormat("EEE", Locale.getDefault());
            weekday.setTimeZone(forecast.timeZone);
            for (WeatherForecast.Day day : forecast.days) {
                LinearLayout column = new LinearLayout(getContext());
                column.setOrientation(VERTICAL);
                column.setGravity(Gravity.CENTER);
                String label = weekday.format(new Date(day.time * 1000));
                String range = Math.round(day.high) + "° / " + Math.round(day.low) + "°";
                column.addView(forecastLabel(label));
                column.addView(new WeatherIcon(getContext(), day.code), new LayoutParams(dp(30), dp(30)));
                column.addView(forecastLabel(range));
                column.setContentDescription(label + ". " + WeatherForecast.conditions(day.code)
                        + ". High " + Math.round(day.high) + forecast.temperatureUnit
                        + ", low " + Math.round(day.low) + forecast.temperatureUnit + ".");
                column.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
                days.addView(column, new LayoutParams(0, LayoutParams.WRAP_CONTENT, 1));
            }
        }
    }

    private TextView forecastLabel(String value) {
        TextView label = new TextView(getContext());
        label.setText(value);
        label.setTextSize(13);
        label.setTextColor(0xffe3e9dd);
        label.setGravity(Gravity.CENTER);
        return label;
    }

    void setDetails(PhotoDetails details) {
        setRow(uploader, details.uploader.isEmpty() ? "" : "Uploaded by " + details.uploader);
        setRow(taken, details.taken.isEmpty() ? "" : "Taken " + details.taken);
        setRow(location, details.location);
    }

    private TextView row(int size) {
        TextView text = new TextView(getContext());
        text.setTextColor(0xffe3e9dd);
        text.setTextSize(size);
        text.setMaxWidth(dp(290));
        text.setMaxLines(2);
        text.setEllipsize(TextUtils.TruncateAt.END);
        text.setGravity(Gravity.END);
        text.setVisibility(GONE);
        details.addView(text);
        return text;
    }

    private static void setRow(TextView row, String value) {
        row.setText(value);
        row.setVisibility(value.isEmpty() ? GONE : VISIBLE);
    }

    private int dp(int value) {
        return Math.round(value * getResources().getDisplayMetrics().density);
    }
}
