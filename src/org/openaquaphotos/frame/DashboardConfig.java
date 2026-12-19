package org.openaquaphotos.frame;

import android.content.SharedPreferences;
import java.net.URI;
import java.util.LinkedHashSet;
import org.json.JSONObject;

final class DashboardConfig {
    static final String URL_KEY = "home_assistant_dashboard";
    static final String ENTITIES_KEY = "home_assistant_entities";
    static final String TOKEN_KEY = "home_assistant_token";
    final String url;
    final String entities;
    final String token;

    static final int URL_FIELD = 0;
    static final int ENTITIES_FIELD = 1;
    static final int TOKEN_FIELD = 2;

    /** A rejected value, with the form field that holds it. */
    static final class Invalid extends IllegalArgumentException {
        final int field;

        Invalid(int field, String message) {
            super(message);
            this.field = field;
        }
    }

    DashboardConfig(SharedPreferences prefs) {
        url = prefs.getString(URL_KEY, "");
        entities = prefs.getString(ENTITIES_KEY, "");
        token = prefs.getString(TOKEN_KEY, "");
    }

    DashboardConfig(DashboardConfig saved, String address, String ids, String secret) {
        url = address.trim();
        URI uri = DashboardUrl.parse(url);
        if (url.length() > 1024 || (!url.isEmpty() && uri == null)) {
            throw new Invalid(URL_FIELD, "Enter a full HTTP or HTTPS address without credentials.");
        }
        if (ids.trim().isEmpty()) {
            if (!secret.trim().isEmpty()) throw new Invalid(ENTITIES_FIELD, "Enter the entity IDs to display.");
            entities = "";
            token = "";
            return;
        }
        if (uri == null || uri.getRawQuery() != null || uri.getRawFragment() != null
                || !("".equals(uri.getPath()) || "/".equals(uri.getRawPath()))) {
            throw new Invalid(URL_FIELD, "For tiles, enter just the server URL, without a dashboard path.");
        }
        LinkedHashSet<String> selected = new LinkedHashSet<>();
        for (String id : ids.split(",", -1)) {
            if (!id.trim().matches("[a-z0-9_]+[.][a-z0-9_]+")) {
                throw new Invalid(ENTITIES_FIELD, "Separate entity IDs with commas, e.g. light.desk, sensor.room.");
            }
            selected.add(id.trim());
        }
        entities = android.text.TextUtils.join(",", selected);
        if (selected.size() > 24 || entities.length() > 1024) {
            throw new Invalid(ENTITIES_FIELD, "Choose up to 24 entities (1,024 characters).");
        }
        token = secret.trim().isEmpty() && saved.url.equals(url) ? saved.token : secret.trim();
        if (!token.matches("[A-Za-z0-9._~-]{1,1024}")) {
            throw new Invalid(TOKEN_FIELD, "Enter a Home Assistant access token for this server.");
        }
    }

    DashboardConfig updated(JSONObject settings) {
        return new DashboardConfig(this, settings.optString("dashboardUrl", url),
                settings.optString("dashboardEntities", entities), settings.optString("dashboardToken", ""));
    }

    void save(SharedPreferences.Editor edit) {
        edit.putString(URL_KEY, url).putString(ENTITIES_KEY, entities).putString(TOKEN_KEY, token);
    }
}
