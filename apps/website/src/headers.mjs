// Response headers, written to dist/_headers by build.mjs. Netlify applies
// _headers for every deploy method (Git, CLI and drag-and-drop), so this is
// the single source; serve.mjs uses the same CSP locally.
//
// The static pages keep a strict, script-free CSP. The web app under /app/
// needs its own script and network rules. Netlify MERGES header rules (two
// CSPs would both be enforced), so the CSP is NOT set on /* : each static page
// gets the strict one and /app/* gets the app one, with no overlap.

export const csp =
  "default-src 'none'; style-src 'self' https://fonts.googleapis.com; font-src https://fonts.gstatic.com; img-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'";

/** CSP for the web app. `connect` are the API / Supabase origins it may call. */
export function appCsp(connect = []) {
  const conn = ["'self'", ...connect].join(' ');
  return [
    "default-src 'none'",
    // Razorpay Checkout: its script, its payment frame, and the calls it makes.
    // Card, UPI and bank details are entered only inside Razorpay's frame.
    "script-src 'self' https://checkout.razorpay.com",
    "frame-src https://api.razorpay.com https://checkout.razorpay.com",
    "style-src 'self' https://fonts.googleapis.com",
    "font-src https://fonts.gstatic.com",
    "img-src 'self' data: https:",
    `connect-src ${conn} https://api.razorpay.com https://lumberjack.razorpay.com`,
    "manifest-src 'self'",
    "base-uri 'none'",
    // Razorpay's frame posts to Razorpay (e.g. netbanking / 3-D Secure redirects).
    "form-action 'self' https://api.razorpay.com",
    "frame-ancestors 'none'",
  ].join('; ');
}

const common = `  X-Content-Type-Options: nosniff
  X-Frame-Options: DENY
  Referrer-Policy: strict-origin-when-cross-origin
  Strict-Transport-Security: max-age=31536000`;

/**
 * @param {string[]} staticPaths  URL paths of the static pages, e.g. "/terms/"
 * @param {{ connect?: string[], withApp?: boolean }} opts
 */
export function buildHeaders(staticPaths, { connect = [], withApp = false } = {}) {
  const rules = [`/*\n${common}\n`];
  for (const p of ['/', ...staticPaths, '/404.html', '/styles.css', '/favicon.svg']) {
    rules.push(`${p}\n  Content-Security-Policy: ${csp}\n  Permissions-Policy: camera=(), microphone=(), geolocation=()\n`);
  }
  if (withApp) {
    rules.push(`/app/*\n  Content-Security-Policy: ${appCsp(connect)}\n  Permissions-Policy: camera=(self), microphone=(self), geolocation=(self)\n  Cache-Control: public, max-age=0, must-revalidate\n`);
    rules.push(`/app/assets/*\n  Cache-Control: public, max-age=31536000, immutable\n`);
  }
  rules.push(`/*.html\n  Cache-Control: public, max-age=0, must-revalidate\n`);
  return rules.join('\n');
}
