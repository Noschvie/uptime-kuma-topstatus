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
        var label = badge.querySelector('.status-detail');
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

    // Theme: the segmented control Light / Dark / Auto in the theme menu and
    // the drawer. Light and Dark are stored; Auto removes the key and follows
    // the system, also when it changes while the page is open.
    var system = window.matchMedia('(prefers-color-scheme: dark)');

    function storedTheme() {
        try {
            var value = localStorage.getItem('theme');
            return value === 'light' || value === 'dark' ? value : 'auto';
        } catch (e) {
            return 'auto';
        }
    }

    function applyTheme(choice) {
        document.documentElement.dataset.theme =
            choice === 'auto' ? (system.matches ? 'dark' : 'light') : choice;
        document.querySelectorAll('[data-theme-choice]').forEach(function (button) {
            button.setAttribute('aria-pressed', String(button.dataset.themeChoice === choice));
        });
        document.querySelectorAll('[data-theme-note]').forEach(function (note) {
            note.hidden = choice !== 'auto';
        });
    }

    applyTheme(storedTheme());
    system.addEventListener('change', function () {
        applyTheme(storedTheme());
    });

    function openMenus() {
        return document.querySelectorAll('details[data-menu][open]');
    }

    document.addEventListener('click', function (event) {
        var target = event.target;
        if (!(target instanceof Element)) {
            return;
        }
        // Menus (<details data-menu>) close on a click outside them.
        openMenus().forEach(function (menu) {
            if (!menu.contains(target)) {
                menu.open = false;
            }
        });

        var choice = target.closest('[data-theme-choice]');
        if (choice) {
            var value = choice.dataset.themeChoice;
            try {
                if (value === 'auto') {
                    localStorage.removeItem('theme');
                } else {
                    localStorage.setItem('theme', value);
                }
            } catch (e) {
                // storage blocked: the choice lasts until the page is reloaded
            }
            applyTheme(value);
            return;
        }

        // Phone header: [data-dialog] opens the navigation drawer as a modal
        // <dialog>; [data-close] and a click on the backdrop close it.
        var opener = target.closest('[data-dialog]');
        if (opener) {
            var dialog = document.getElementById(opener.dataset.dialog);
            if (dialog instanceof HTMLDialogElement && typeof dialog.showModal === 'function') {
                event.preventDefault();
                openMenus().forEach(function (menu) {
                    menu.open = false;
                });
                dialog.showModal();
            }
            return;
        }
        if (target.closest('[data-close]')) {
            var parent = target.closest('dialog');
            if (parent) {
                parent.close();
            }
            return;
        }
        if (target instanceof HTMLDialogElement && target.open) {
            target.close(); // the backdrop
        }
    });

    // Escape closes an open menu and puts the focus back on its button.
    document.addEventListener('keydown', function (event) {
        if (event.key !== 'Escape') {
            return;
        }
        openMenus().forEach(function (menu) {
            menu.open = false;
            var summary = menu.querySelector('summary');
            if (summary) {
                summary.focus();
            }
        });
    });

    connect();
})();
