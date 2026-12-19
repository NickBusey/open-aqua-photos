package org.openaquaphotos.frame;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import org.json.JSONException;
import org.json.JSONObject;

final class HomeAssistantApi {
    private final DashboardConfig config;

    HomeAssistantApi(DashboardConfig config) {
        this.config = config;
    }

    static final class ResponseError extends IOException {
        final int status;

        ResponseError(int status) {
            this.status = status;
        }
    }

    JSONObject state(String id) throws IOException, JSONException {
        return new JSONObject(request("states/" + id, null));
    }

    void setPower(String id, boolean on) throws IOException, JSONException {
        String domain = id.substring(0, id.indexOf('.'));
        if (!domain.equals("light") && !domain.equals("switch")) throw new IllegalArgumentException();
        request("services/" + domain + (on ? "/turn_on" : "/turn_off"),
                new JSONObject().put("entity_id", id).toString());
    }

    private String request(String endpoint, String body) throws IOException {
        URL url = new URL(new URL(config.url), "/api/" + endpoint);
        HttpURLConnection connection = (HttpURLConnection) url.openConnection();
        try {
            // Never forward the access token to a redirect target.
            connection.setInstanceFollowRedirects(false);
            connection.setConnectTimeout(5000);
            connection.setReadTimeout(8000);
            connection.setUseCaches(false);
            connection.setRequestProperty("Authorization", "Bearer " + config.token);
            if (body != null) {
                byte[] data = body.getBytes(StandardCharsets.UTF_8);
                connection.setRequestMethod("POST");
                connection.setRequestProperty("Content-Type", "application/json");
                connection.setFixedLengthStreamingMode(data.length);
                connection.setDoOutput(true);
                try (OutputStream out = connection.getOutputStream()) {
                    out.write(data);
                }
            }
            int status = connection.getResponseCode();
            if (status != 200) throw new ResponseError(status);
            if (body != null) return "";
            try (InputStream in = connection.getInputStream(); ByteArrayOutputStream result = new ByteArrayOutputStream()) {
                byte[] buffer = new byte[4096];
                for (int n; (n = in.read(buffer)) != -1;) {
                    if (result.size() + n > 512 * 1024) throw new IOException("Response too large");
                    result.write(buffer, 0, n);
                }
                return result.toString("UTF-8");
            }
        } finally {
            connection.disconnect();
        }
    }
}
