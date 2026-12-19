package org.openaquaphotos.frame;

import java.net.URI;
import java.net.URISyntaxException;

final class DashboardUrl {
    private DashboardUrl() {}

    static URI parse(String value) {
        try {
            URI uri = new URI(value);
            if (uri.getHost() == null || uri.getRawUserInfo() != null
                    || uri.getPort() == 0 || uri.getPort() > 65535
                    || uri.getRawAuthority().endsWith(":")
                    || !("https".equalsIgnoreCase(uri.getScheme()) || "http".equalsIgnoreCase(uri.getScheme()))) {
                return null;
            }
            return uri;
        } catch (URISyntaxException invalid) {
            return null;
        }
    }

    static boolean sameOrigin(URI dashboard, String target) {
        URI other = parse(target);
        return other != null && dashboard.getScheme().equalsIgnoreCase(other.getScheme())
                && dashboard.getHost().equalsIgnoreCase(other.getHost()) && port(dashboard) == port(other);
    }

    private static int port(URI uri) {
        if (uri.getPort() != -1) return uri.getPort();
        return "https".equalsIgnoreCase(uri.getScheme()) ? 443 : 80;
    }
}
