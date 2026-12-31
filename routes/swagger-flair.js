(function () {
  var light = /(?:\?|&)theme=light(?:&|$)/.test(window.location.search);
  document.documentElement.setAttribute("data-cu-theme", light ? "light" : "dark");

  function addBar(info) {
    if (document.querySelector(".cu-flair-bar")) return;
    var bar = document.createElement("div");
    bar.className = "cu-flair-bar";
    var left = document.createElement("div");
    left.className = "cu-flair-meta";
    var ver = (info && info.version) || "dev";
    var hash = (info && info.gitHash) || "unknown";
    left.textContent = "🐴 " + ver + " · " + hash;
    var right = document.createElement("div");
    right.innerHTML = '<a href="/openapi.json">openapi.json</a> · <a href="/openapi-3.0.json">openapi-3.0.json</a>';
    bar.appendChild(left);
    bar.appendChild(right);
    var topbar = document.querySelector(".swagger-ui .topbar");
    if (topbar && topbar.parentNode) {
      topbar.parentNode.insertBefore(bar, topbar.nextSibling);
    } else {
      document.body.insertBefore(bar, document.body.firstChild);
    }
  }

  function addFoot() {
    if (document.querySelector(".cu-flair-foot")) return;
    var wrap = document.querySelector(".swagger-ui");
    if (!wrap || !document.querySelector(".opblock")) return;
    var foot = document.createElement("div");
    foot.className = "cu-flair-foot";
    foot.textContent = "🐴 still a donkey. poke /ping if you're lost, or /help if you forgot the map.";
    wrap.appendChild(foot);
  }

  function boot() {
    fetch("/version").then(function (r) { return r.json(); }).then(addBar).catch(function () { addBar(null); });
    addFoot();
  }

  var tries = 0;
  var timer = setInterval(function () {
    tries++;
    boot();
    if ((document.querySelector(".cu-flair-bar") && document.querySelector(".cu-flair-foot")) || tries > 40) {
      clearInterval(timer);
    }
  }, 100);
})();
