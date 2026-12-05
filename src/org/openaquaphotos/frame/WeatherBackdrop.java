package org.openaquaphotos.frame;

import android.graphics.Canvas;
import android.graphics.ColorFilter;
import android.graphics.LinearGradient;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.PixelFormat;
import android.graphics.Rect;
import android.graphics.RectF;
import android.graphics.Shader;
import android.graphics.drawable.Drawable;

final class WeatherBackdrop extends Drawable {
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Path rounded = new Path();
    private final float corner;
    private int condition = -1;
    private boolean daylight;
    private boolean twilight;
    private boolean decorative;

    WeatherBackdrop(float corner) {
        this.corner = corner;
    }

    void setScene(int code, boolean daylight, boolean twilight, boolean decorative) {
        if (condition == code && this.daylight == daylight && this.twilight == twilight
                && this.decorative == decorative) return;
        condition = code;
        this.daylight = daylight;
        this.twilight = twilight;
        this.decorative = decorative;
        invalidateSelf();
    }

    @Override protected void onBoundsChange(Rect bounds) {
        rounded.reset();
        rounded.addRoundRect(new RectF(bounds), corner, corner, Path.Direction.CW);
    }

    @Override public void draw(Canvas canvas) {
        Rect bounds = getBounds();
        if (bounds.isEmpty()) return;
        if (!decorative) {
            paint.setColor(0xdc101613);
            canvas.drawPath(rounded, paint);
            return;
        }
        canvas.save();
        canvas.clipPath(rounded);
        float left = bounds.left;
        float top = bounds.top;
        float width = bounds.width();
        float height = bounds.height();
        int sky = twilight ? 0xee493457 : daylight ? (condition <= 2 ? 0xe02a4e65 : 0xee293d52) : 0xef14243f;
        int horizon = twilight ? 0xf4653d37 : daylight ? 0xef1d3336 : 0xf00e1829;
        paint.setShader(new LinearGradient(left, top, left, top + height, sky, horizon, Shader.TileMode.CLAMP));
        paint.setAlpha(255);
        canvas.drawRect(bounds, paint);
        paint.setShader(null);
        float scale = Math.min(width, height);
        float discX = left + .22f * width;
        float discY = top + .25f * height;
        if (condition <= 2 && daylight) {
            paint.setColor(0x24ffce79);
            canvas.drawCircle(discX, discY, scale * .24f, paint);
            paint.setColor(0x46ffe0a2);
            canvas.drawCircle(discX, discY, scale * .16f, paint);
        } else if (!daylight && !twilight) {
            paint.setColor(0x39b9d9f2);
            canvas.drawCircle(discX, discY, scale * .13f, paint);
            for (int i = 0; i < 16; i++) {
                float x = left + width * ((i * 37 + 11) % 100) / 100;
                float y = top + height * ((i * 29 + 17) % 61) / 100;
                canvas.drawCircle(x, y, scale * (.0025f + (i % 3) * .001f), paint);
            }
        }
        if (condition >= 2) clouds(canvas, left, top, width, height);
        if (condition >= 51) precipitation(canvas, left, top, width, height, scale);
        canvas.restore();
    }

    private void clouds(Canvas canvas, float left, float top, float width, float height) {
        paint.setColor(condition >= 95 ? 0x348396bc : 0x2bbedaef);
        float y = top + height * .38f;
        canvas.drawOval(left - width * .14f, y - height * .07f, left + width * .53f, y + height * .10f, paint);
        canvas.drawOval(left + width * .12f, y - height * .19f, left + width * .45f, y + height * .09f, paint);
        canvas.drawOval(left + width * .47f, y - height * .11f, left + width * 1.1f, y + height * .07f, paint);
        if (condition == 45 || condition == 48) {
            paint.setColor(0x408cacc2);
            canvas.drawOval(left - width * .15f, y + height * .12f,
                    left + width * 1.15f, y + height * .32f, paint);
        }
    }

    private void precipitation(Canvas canvas, float left, float top, float width, float height, float scale) {
        boolean snow = (condition >= 71 && condition <= 77) || condition == 85 || condition == 86;
        paint.setColor(snow ? 0x42ddf5ff : 0x3596dbfb);
        paint.setStrokeWidth(scale * .006f);
        paint.setStrokeCap(Paint.Cap.ROUND);
        for (int i = 0; i < 22; i++) {
            float x = left + width * ((i * 39 + 7) % 100) / 100;
            float y = top + height * (.4f + ((i * 17) % 61) / 100f);
            if (snow) canvas.drawCircle(x, y, scale * .0075f, paint);
            else canvas.drawLine(x, y, x - scale * .017f, y + scale * .043f, paint);
        }
    }

    @Override public void setAlpha(int alpha) {}
    @Override public void setColorFilter(ColorFilter filter) {}
    @Override public int getOpacity() { return PixelFormat.TRANSLUCENT; }
}
