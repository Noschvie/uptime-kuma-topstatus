// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Live updates: connects to GET /ws and turns every message {type, data}
// into the DOM event "tks:<type>" on <body>. The fragments reload
// themselves on these events (hx-trigger="tks:metrics_update from:body").
// After a connect the service sends the current state, so the page is
// up to date again after every reconnect.
(function () {
    'use strict';

    var labels = { connecting: 'Connecting…', open: 'Connected', closed: 'Disconnected' };
    var delay = 1000;

    function setState(state) {
        var badge = document.getElementById('ws-badge');
        if (!badge) {
            return;
        }
        badge.dataset.state = state;
        var label = badge.querySelector('.label');
        if (label) {
            label.textContent = labels[state];
        }
    }

    function connect() {
        var scheme = location.protocol === 'https:' ? 'wss://' : 'ws://';
        var ws = new WebSocket(scheme + location.host + '/ws');
        ws.onopen = function () {
            delay = 1000;
            setState('open');
        };
        ws.onmessage = function (event) {
            var msg;
            try {
                msg = JSON.parse(event.data);
            } catch (e) {
                return;
            }
            if (msg && typeof msg.type === 'string') {
                document.body.dispatchEvent(new CustomEvent('tks:' + msg.type, { detail: msg.data }));
            }
        };
        ws.onclose = function () {
            setState('closed');
            setTimeout(connect, delay);
            delay = Math.min(delay * 2, 30000);
        };
    }

    // Theme toggle: switches between light and dark and stores the choice.
    document.addEventListener('click', function (event) {
        var toggle = event.target.closest('[data-theme-toggle]');
        if (!toggle) {
            return;
        }
        var root = document.documentElement;
        var current = root.dataset.theme ||
            (window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
        var next = current === 'dark' ? 'light' : 'dark';
        root.dataset.theme = next;
        try {
            localStorage.setItem('theme', next);
        } catch (e) {
            // storage blocked: the choice lasts until the page is reloaded
        }
    });

    connect();
})();
