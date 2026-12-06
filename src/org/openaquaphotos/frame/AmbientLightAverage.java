package org.openaquaphotos.frame;

import java.util.ArrayDeque;

final class AmbientLightAverage {
    private static final long WINDOW_MS = 60_000;

    private final ArrayDeque<Interval> history = new ArrayDeque<>();
    private float currentLux;
    private boolean hasReading;

    void add(float lux, long timeMs) {
        if (hasReading && currentLux == lux) return;
        if (hasReading) history.addLast(new Interval(currentLux, timeMs));
        currentLux = lux;
        hasReading = true;
    }

    double average(long nowMs) {
        long startMs = nowMs - WINDOW_MS;
        while (!history.isEmpty() && history.getFirst().endMs <= startMs) {
            history.removeFirst();
        }

        // Each reading holds until the next one. The first reading also seeds the window.
        double total = 0;
        for (Interval interval : history) {
            total += (interval.endMs - startMs) * (double) interval.lux;
            startMs = interval.endMs;
        }
        total += (nowMs - startMs) * (double) currentLux;
        return total / WINDOW_MS;
    }

    void clear() {
        history.clear();
        currentLux = 0;
        hasReading = false;
    }

    private static final class Interval {
        final float lux;
        final long endMs;

        Interval(float lux, long endMs) {
            this.lux = lux;
            this.endMs = endMs;
        }
    }
}
