enable_wifi_return_button() {
    if dumpsys package org.openaquaphotos.frame |
        grep -Eq '^[[:space:]]*android\.permission\.SYSTEM_ALERT_WINDOW[[:space:]]*$'; then
        appops set --user 0 org.openaquaphotos.frame SYSTEM_ALERT_WINDOW allow
    fi
}
