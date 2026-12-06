package org.openaquaphotos.frame;

import android.content.Context;
import android.hardware.Sensor;
import android.hardware.SensorEvent;
import android.hardware.SensorEventListener;
import android.hardware.SensorManager;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.view.Window;
import android.view.WindowManager;

final class DisplayBrightness implements SensorEventListener {
    static final int SYSTEM = 0;
    static final int MANUAL = 1;
    static final int AMBIENT = 2;
    static final int MIN_PERCENT = 8;
    private static final long AMBIENT_UPDATE_MS = 1_000;

    private final Window window;
    private final SensorManager sensors;
    private final Sensor light;
    private final Handler handler = new Handler(Looper.getMainLooper());
    private final AmbientLightAverage ambientLight = new AmbientLightAverage();
    private final Runnable ambientUpdate = this::updateAmbientLevel;
    private boolean listening;
    private float level = -1;

    DisplayBrightness(Context context, Window window) {
        this.window = window;
        sensors = (SensorManager) context.getSystemService(Context.SENSOR_SERVICE);
        light = sensors == null ? null : sensors.getDefaultSensor(Sensor.TYPE_LIGHT);
    }

    boolean hasLightSensor() {
        return light != null;
    }

    void start(int mode, int percent) {
        if (mode == AMBIENT && listening) return;
        stop();
        if (mode == MANUAL) {
            setLevel(window, manualLevel(percent));
        } else if (mode == AMBIENT && light != null) {
            listening = sensors.registerListener(this, light, SensorManager.SENSOR_DELAY_NORMAL);
        }
    }

    // Asks for the backlight's lowest level, which turns it off on some panels.
    void off() {
        stop();
        setLevel(window, WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_OFF);
    }

    void stop() {
        if (listening) sensors.unregisterListener(this);
        listening = false;
        handler.removeCallbacks(ambientUpdate);
        ambientLight.clear();
        level = -1;
        setLevel(window, -1);
    }

    @Override public void onSensorChanged(SensorEvent event) {
        if (!listening || event.values.length == 0 || !Float.isFinite(event.values[0])) return;
        ambientLight.add(Math.max(0, event.values[0]), event.timestamp / 1_000_000L);
        if (level < 0) updateAmbientLevel();
    }

    private void updateAmbientLevel() {
        double lux = ambientLight.average(SystemClock.elapsedRealtime());
        float target = (float) (0.10 + 0.90 * Math.min(1, Math.log1p(lux) / Math.log1p(500)));
        if (level < 0 || Math.abs(level - target) >= 0.04f) {
            level = target;
            setLevel(window, level);
        }
        // Light sensors can report only when lux changes. Keep updating between readings.
        handler.postDelayed(ambientUpdate, AMBIENT_UPDATE_MS);
    }

    @Override public void onAccuracyChanged(Sensor sensor, int accuracy) {}

    static float manualLevel(int percent) {
        return Math.max(MIN_PERCENT, Math.min(100, percent)) / 100f;
    }

    static void setLevel(Window window, float level) {
        WindowManager.LayoutParams params = window.getAttributes();
        if (params.screenBrightness != level) {
            params.screenBrightness = level;
            window.setAttributes(params);
        }
    }
}
