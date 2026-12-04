/*
 * Dispatch Engine — live delivery tracking for your site.
 *
 *   <script src="https://<dispatch-engine>/embed/dispatch-tracking.js" defer></script>
 *   <dispatch-tracking token="tt_…" accent="0f766e"></dispatch-tracking>
 *
 * The token comes from your backend (POST /v1/jobs/{id}/tracking) and covers
 * one delivery. The map, the partner's live position, the route and the ETA
 * are rendered by Dispatch Engine in a sandboxed frame: your page needs no
 * map library and never handles an API key.
 *
 * Attributes: token (required), accent (hex colour without '#', optional).
 * Size it with CSS; default height 560px.
 */
(() => {
  if (customElements.get("dispatch-tracking")) return;
  const origin = new URL(document.currentScript ? document.currentScript.src : location.href).origin;

  class DispatchTracking extends HTMLElement {
    static get observedAttributes() {
      return ["token", "accent"];
    }
    connectedCallback() {
      if (!this.shadowRoot) {
        const root = this.attachShadow({ mode: "open" });
        root.innerHTML =
          "<style>:host{display:block;height:560px;border-radius:12px;overflow:hidden}" +
          "iframe{border:0;width:100%;height:100%;display:block}</style><iframe title=\"Delivery tracking\"></iframe>";
      }
      this.render();
    }
    attributeChangedCallback() {
      if (this.shadowRoot) this.render();
    }
    render() {
      const token = this.getAttribute("token");
      const frame = this.shadowRoot.querySelector("iframe");
      if (!token) return;
      const accent = (this.getAttribute("accent") || "").replace(/^#/, "");
      const query = /^[0-9a-fA-F]{6}$/.test(accent) ? "?accent=" + accent : "";
      const src = origin + "/track.html" + query + "#" + encodeURIComponent(token);
      if (frame.src !== src) frame.src = src;
      frame.setAttribute("referrerpolicy", "no-referrer");
    }
  }
  customElements.define("dispatch-tracking", DispatchTracking);
})();
