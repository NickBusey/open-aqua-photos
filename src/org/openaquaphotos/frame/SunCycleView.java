package org.openaquaphotos.frame;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;
import android.view.View;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;

final class SunCycleView extends View {
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Path path = new Path();
    private SunCycle.Day day;
    private long now;
    private String rise = "";
    private String set = "";
    private String countdown = "";

    SunCycleView(Context context) {
        super(context);
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_YES);
    }

    void update(WeatherForecast forecast, long now) {
        day = forecast.sunCycle.today(now);
        this.now = now;
        setVisibility(day == null ? GONE : VISIBLE);
        if (day != null) {
            SimpleDateFormat display = new SimpleDateFormat(
                    android.text.format.DateFormat.is24HourFormat(getContext()) ? "HH:mm" : "h:mm a",
                    Locale.getDefault());
            display.setTimeZone(forecast.timeZone);
            rise = "Sunrise " + display.format(new Date(day.sunrise * 1000));
            set = "Sunset " + display.format(new Date(day.sunset * 1000));
            countdown = forecast.sunCycle.nextEvent(now);
            setContentDescription(rise + ". " + set + ". " + countdown);
            invalidate();
        }
    }

    @Override protected void onMeasure(int widthSpec, int heightSpec) {
        setMeasuredDimension(resolveSize(Math.round(dp(292)), widthSpec),
                resolveSize(Math.round(dp(96)), heightSpec));
    }

    @Override protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        if (day == null) return;
        float left = dp(7);
        float right = getWidth() - dp(7);
        float horizon = dp(41);
        paint.setColor(0x25ffc779);
        if (day.dawn > 0) {
            canvas.drawRect(x(day.dawn, left, right), dp(13), x(day.sunrise, left, right), dp(60), paint);
            canvas.drawRect(x(day.sunset, left, right), dp(13), x(day.dusk, left, right), dp(60), paint);
        }
        paint.setColor(0x669fc4de);
        paint.setStrokeWidth(dp(1));
        canvas.drawLine(left, horizon, right, horizon, paint);
        curve(canvas, day.start, day.sunrise, left, right, horizon, 0xff92abc5);
        curve(canvas, day.sunrise, day.sunset, left, right, horizon, 0xffffcf78);
        curve(canvas, day.sunset, day.end, left, right, horizon, 0xff92abc5);

        paint.setColor(0x66f3f4ee);
        float marker = x(now, left, right);
        canvas.drawLine(marker, dp(11), marker, dp(60), paint);
        paint.setColor(day.daylight(now) || day.twilight(now) ? 0xffffda85 : 0xffb9d9f2);
        canvas.drawCircle(marker, y(now, horizon), dp(4), paint);

        label(canvas, rise, left, dp(72), Paint.Align.LEFT, 0xffe3e9dd);
        label(canvas, set, right, dp(72), Paint.Align.RIGHT, 0xffe3e9dd);
        label(canvas, countdown, (left + right) / 2, dp(89), Paint.Align.CENTER, 0xffffcf78);
    }

    private void curve(Canvas canvas, long start, long end, float left, float right, float horizon, int color) {
        if (end <= start) return;
        path.reset();
        path.moveTo(x(start, left, right), y(start, horizon));
        for (int i = 1; i <= 32; i++) {
            long t = start + (end - start) * i / 32;
            path.lineTo(x(t, left, right), y(t, horizon));
        }
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeWidth(dp(1.8f));
        paint.setColor(color);
        canvas.drawPath(path, paint);
        paint.setStyle(Paint.Style.FILL);
    }

    private float x(long seconds, float left, float right) {
        double proportion = (seconds - day.start) / (double) (day.end - day.start);
        return left + (right - left) * (float) Math.max(0, Math.min(1, proportion));
    }

    private float y(long seconds, float horizon) {
        if (seconds < day.sunrise) {
            double elapsed = (seconds - day.start) / (double) (day.sunrise - day.start);
            return horizon + dp(14) * (float) Math.cos(Math.PI / 2 * elapsed);
        }
        if (seconds > day.sunset) {
            double elapsed = (seconds - day.sunset) / (double) (day.end - day.sunset);
            return horizon + dp(14) * (float) Math.sin(Math.PI / 2 * elapsed);
        }
        double daylight = (seconds - day.sunrise) / (double) (day.sunset - day.sunrise);
        return horizon - dp(27) * (float) Math.sin(Math.PI * daylight);
    }

    private void label(Canvas canvas, String text, float x, float y, Paint.Align align, int color) {
        paint.setTextSize(dp(11.5f));
        paint.setTextAlign(align);
        paint.setColor(color);
        canvas.drawText(text, x, y, paint);
    }

    private float dp(float size) {
        return size * getResources().getDisplayMetrics().density;
    }
}
