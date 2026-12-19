package org.openaquaphotos.frame;

import android.content.Context;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.widget.GridLayout;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import java.io.IOException;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import org.json.JSONException;
import org.json.JSONObject;

// Native tiles work on the stock Android 7 frame, whose WebView predates the HA frontend.
final class HomeAssistantTiles extends LinearLayout {
    private final Handler main = new Handler(Looper.getMainLooper());
    private final ExecutorService worker = Executors.newSingleThreadExecutor();
    private final List<Tile> tiles = new ArrayList<>();
    private final HomeAssistantApi api;
    private final TextView status;
    private final Runnable refresh = this::load;
    private boolean busy;

    HomeAssistantTiles(Context context, DashboardConfig config) {
        super(context);
        api = new HomeAssistantApi(config);
        setOrientation(VERTICAL);
        status = text(15);
        status.setGravity(Gravity.CENTER);
        addView(status, new LayoutParams(-1, dp(38)));
        ScrollView scroll = new ScrollView(context);
        addView(scroll, new LayoutParams(-1, 0, 1));
        GridLayout grid = new GridLayout(context);
        String[] ids = config.entities.split(",");
        int columns = Math.min(ids.length, Math.max(1, Math.min(4, getResources().getConfiguration().screenWidthDp / 220)));
        grid.setColumnCount(columns);
        grid.setPadding(dp(10), 0, dp(10), dp(12));
        scroll.addView(grid);
        for (String id : ids) {
            Tile tile = new Tile(id);
            tiles.add(tile);
            GridLayout.LayoutParams params = new GridLayout.LayoutParams(
                    GridLayout.spec(GridLayout.UNDEFINED), GridLayout.spec(GridLayout.UNDEFINED, 1f));
            params.width = 0;
            params.height = dp(136);
            params.setMargins(dp(6), dp(6), dp(6), dp(6));
            grid.addView(tile, params);
        }
    }

    private int dp(int size) {
        return Math.round(size * getResources().getDisplayMetrics().density);
    }

    private TextView text(int size) {
        TextView label = new TextView(getContext());
        label.setTextSize(size);
        label.setTextColor(Color.WHITE);
        label.setSingleLine();
        label.setEllipsize(android.text.TextUtils.TruncateAt.END);
        return label;
    }

    private final class Tile extends LinearLayout {
        final String id;
        final TextView name = text(17);
        final TextView value = text(25);
        final TextView action = text(14);

        Tile(String id) {
            super(HomeAssistantTiles.this.getContext());
            this.id = id;
            setOrientation(VERTICAL);
            setGravity(Gravity.CENTER_VERTICAL);
            setPadding(dp(18), 0, dp(18), 0);
            name.setText(id);
            value.setTypeface(Typeface.DEFAULT_BOLD);
            addView(name);
            addView(value);
            addView(action);
            display("…", "", false);
        }

        void update(JSONObject entity) {
            if (entity == null) {
                display("Not found", id, false);
                return;
            }
            JSONObject attributes = entity.optJSONObject("attributes");
            name.setText(attributes == null ? id : attributes.optString("friendly_name", id));
            String state = entity.optString("state", "unknown");
            String unit = attributes == null ? "" : attributes.optString("unit_of_measurement", "");
            boolean on = state.equals("on");
            boolean control = (on || state.equals("off")) && (id.startsWith("light.") || id.startsWith("switch."));
            display(state + (unit.isEmpty() ? "" : " " + unit), control ? (on ? "Tap to turn off" : "Tap to turn on") : id, on);
            if (control) setOnClickListener(v -> refresh(this, !on));
        }

        void display(String state, String hint, boolean on) {
            setOnClickListener(null);
            setClickable(false);
            value.setText(state);
            action.setText(hint);
            action.setTextColor(0xffb4dfca);
            GradientDrawable background = new GradientDrawable();
            background.setCornerRadius(dp(16));
            background.setColor(on ? 0xff17634e : 0xff25362f);
            setBackground(background);
        }
    }

    void load() {
        refresh(null, false);
    }

    private void refresh(Tile target, boolean on) {
        if (worker.isShutdown()) return;
        if (busy) {
            if (target != null) android.widget.Toast.makeText(getContext(), "Refresh in progress. Tap again shortly.",
                    android.widget.Toast.LENGTH_SHORT).show();
            return;
        }
        busy = true;
        main.removeCallbacks(refresh);
        status.setText(target == null ? "Refreshing…" : "Updating " + target.name.getText() + "…");
        worker.execute(() -> {
            try {
                if (target != null) api.setPower(target.id, on);
                for (Tile tile : tiles) {
                    if (worker.isShutdown()) return;
                    try {
                        JSONObject entity = api.state(tile.id);
                        main.post(() -> tile.update(entity));
                    } catch (HomeAssistantApi.ResponseError error) {
                        if (error.status != 404) throw error;
                        main.post(() -> tile.update(null));
                    }
                }
                finish("Updates every 15 seconds", true);
            } catch (HomeAssistantApi.ResponseError error) {
                boolean denied = error.status == 401 || error.status == 403;
                finish(denied ? "Access denied. Check your Home Assistant token and permissions."
                        : "Home Assistant returned HTTP " + error.status + ". Check the server URL.", false);
            } catch (IOException | JSONException error) {
                finish("Connection failed. Check the server and Wi-Fi. Retrying…", true);
            }
        });
    }

    private void finish(String message, boolean retry) {
        main.post(() -> {
            if (worker.isShutdown()) return;
            busy = false;
            status.setText(message);
            if (retry) main.postDelayed(refresh, 15000);
        });
    }

    void close() {
        worker.shutdownNow();
        main.removeCallbacksAndMessages(null);
    }
}
