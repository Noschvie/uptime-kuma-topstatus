// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Sets the theme before the first paint, so the page never flashes light in
// dark mode. The stored choice (Light/Dark) wins; without one the system
// setting applies (Auto). viewer.js keeps it up to date and drives the theme
// control.
(function () {
    'use strict';
    var choice = null;
    try {
        choice = localStorage.getItem('theme');
    } catch (e) {
        // storage blocked: follow the system setting
    }
    if (choice !== 'light' && choice !== 'dark') {
        choice = window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
    }
    document.documentElement.dataset.theme = choice;
    // Scripts run: the phone header with its drawer replaces the view row.
    document.documentElement.classList.add('js');
})();
