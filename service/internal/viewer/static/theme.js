// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Applies the stored theme ("light" or "dark") before the first paint.
// Without a stored choice, viewer.css follows prefers-color-scheme.
(function () {
    'use strict';
    try {
        var theme = localStorage.getItem('theme');
        if (theme === 'light' || theme === 'dark') {
            document.documentElement.dataset.theme = theme;
        }
    } catch (e) {
        // storage blocked: follow the system setting
    }
})();
