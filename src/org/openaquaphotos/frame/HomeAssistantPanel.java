package org.openaquaphotos.frame;

import android.content.Context;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.view.Gravity;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.TextView;
import android.widget.Toast;
import java.net.URI;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

final class HomeAssistantPanel extends LinearLayout {
    private final URI dashboard;
    private final ProgressBar progress;
    private final TextView error;
    private WebView browser;
    private final HomeAssistantTiles tiles;

    HomeAssistantPanel(Context context, DashboardConfig config, LinearLayout toolbar) {
        super(context);
        dashboard = DashboardUrl.parse(config.url);
        setOrientation(VERTICAL);
        setBackgroundColor(0xff101914);
        setClickable(true);
        addView(toolbar, new LayoutParams(-1, -2));
        progress = new ProgressBar(context, null, android.R.attr.progressBarStyleHorizontal);
        progress.setIndeterminate(true);
        addView(progress, new LayoutParams(-1, -2));
        error = new TextView(context);
        error.setGravity(Gravity.CENTER);
        error.setTextColor(Color.WHITE);
        error.setTextSize(17);
        addView(error, new LayoutParams(-1, 0, 1));
        tiles = config.entities.isEmpty() ? null : new HomeAssistantTiles(context, config);
        if (tiles != null) {
            progress.setVisibility(GONE);
            error.setVisibility(GONE);
            addView(tiles, new LayoutParams(-1, 0, 1));
        }
        load();
    }

    void load() {
        if (tiles != null) {
            tiles.load();
            return;
        }
        if (browser == null) {
            try {
                browser = new WebView(getContext());
            } catch (RuntimeException unavailable) {
                showError("WebView is unavailable. Configure native tiles in Settings → Home Assistant dashboard.");
                return;
            }
            WebSettings settings = browser.getSettings();
            // Stock Aqua firmware ships with Chromium 52. Avoid a blank login screen.
            Matcher chrome = Pattern.compile("Chrome/([0-9]{1,3})[.]").matcher(settings.getUserAgentString());
            if (chrome.find() && Integer.parseInt(chrome.group(1)) < 67) {
                browser.destroy();
                browser = null;
                showError("This WebView is too old for the Home Assistant web dashboard.\n"
                        + "In Settings → Home Assistant dashboard, enter the server URL, entity IDs and token for native tiles.");
                return;
            }
            settings.setAllowFileAccess(false);
            settings.setAllowContentAccess(false);
            settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
            settings.setDomStorageEnabled(true);
            settings.setJavaScriptEnabled(true);
            browser.setWebViewClient(new DashboardClient());
            addView(browser, new LayoutParams(-1, 0, 1));
        }
        error.setVisibility(GONE);
        browser.setVisibility(VISIBLE);
        progress.setVisibility(VISIBLE);
        browser.loadUrl(dashboard.toString());
    }

    private void showError(String message) {
        if (browser != null) browser.setVisibility(GONE);
        progress.setVisibility(INVISIBLE);
        error.setText(message);
        error.setVisibility(VISIBLE);
    }

    private final class DashboardClient extends WebViewClient {
        @Override public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
            if (!request.isForMainFrame() || DashboardUrl.sameOrigin(dashboard, request.getUrl().toString())) {
                return false;
            }
            Toast.makeText(getContext(), "Only links on this Home Assistant server can open here.",
                    Toast.LENGTH_SHORT).show();
            return true;
        }

        @Override public void onPageStarted(WebView view, String url, Bitmap icon) {
            progress.setVisibility(VISIBLE);
        }

        @Override public void onPageFinished(WebView view, String url) {
            progress.setVisibility(INVISIBLE);
        }

        @Override public void onReceivedError(WebView view, WebResourceRequest request, WebResourceError failure) {
            if (request.isForMainFrame()) {
                showError("Could not open Home Assistant. Check the address and Wi-Fi, then tap Reload."
                        + "\n" + failure.getDescription());
            }
        }
    }

    void close() {
        if (tiles != null) tiles.close();
        if (browser != null) {
            removeView(browser);
            browser.destroy();
            browser = null;
        }
    }
}
