window.Vue = { version: '3.4.21', createApp: function () {} };
document.getElementById('app').innerHTML = '<div class="vue-app"><h1>Items</h1></div>';
document.cookie = 'session_hint=1; path=/';
fetch('/api/items').catch(function () {});
