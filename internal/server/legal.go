package server

import (
	"net/http"
)

const legalPageStyle = `
  body {
    margin: 0;
    background: #FAF7F2;
    color: #1c1917;
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif;
    line-height: 1.6;
  }
  main {
    max-width: 720px;
    margin: 0 auto;
    padding: 48px 24px 72px;
  }
  .card {
    background: #ffffff;
    border: 1px solid #e7e5e4;
    border-radius: 16px;
    padding: 36px 32px;
  }
  h1 {
    margin: 0 0 8px;
    font-size: 1.75rem;
    letter-spacing: -0.02em;
  }
  .meta {
    margin: 0 0 28px;
    color: #78716c;
    font-size: 0.9rem;
  }
  h2 {
    margin: 28px 0 8px;
    font-size: 1.1rem;
  }
  p, li {
    color: #44403c;
    font-size: 0.96rem;
  }
  ul {
    padding-left: 20px;
  }
  a {
    color: #1c1917;
    text-decoration: underline;
    text-underline-offset: 2px;
  }
  footer {
    margin-top: 28px;
    padding-top: 16px;
    border-top: 1px solid #e7e5e4;
    font-size: 0.85rem;
    color: #78716c;
    display: flex;
    gap: 16px;
    flex-wrap: wrap;
  }
`

const privacyPolicyHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>Privacy Policy — Recipe Lab</title>
  <style>` + legalPageStyle + `</style>
</head>
<body>
  <main>
    <div class="card">
      <h1>Privacy Policy</h1>
      <p class="meta">Recipe Lab (recipelab.eat) &middot; Last updated: December 2026</p>

      <h2>1. Overview</h2>
      <p>Recipe Lab is a private, invite-only household recipe manager hosted at <a href="https://recipelab.eat">https://recipelab.eat</a>. Access is restricted to pre-approved household members on an email allowlist.</p>

      <h2>2. Information We Collect</h2>
      <ul>
        <li><strong>Google Sign-In profile data:</strong> When you sign in with Google, we request only basic identity scopes (<code>openid</code>, <code>email</code>, and <code>profile</code>) to verify that your email address is on the household allowlist and to display your name and profile photo inside the app. We do not request access to Gmail, Google Drive, Calendar, Contacts, or any other Google Workspace data.</li>
        <li><strong>Recipes and household content:</strong> Recipes, meal logs, cooking notes, tags, and optional recipe photos that you create or upload.</li>
        <li><strong>Basic operational telemetry:</strong> Server logs, performance traces, and cookieless page-view analytics used solely to operate and improve the service.</li>
      </ul>

      <h2>3. How We Use and Store Your Information</h2>
      <p>Your information is used solely to authenticate your session and provide the Recipe Lab application. We do not sell, rent, or share your personal data with third parties for advertising or marketing. Data is stored in Microsoft Azure (Australia East) and protected in transit with HTTPS.</p>

      <h2>4. Cookies</h2>
      <p>Recipe Lab uses a single HTTP-only, secure session cookie to keep you signed in after authenticating with Google. No third-party advertising cookies are used.</p>

      <h2>5. Data Retention &amp; Deletion</h2>
      <p>Household members can export their recipe library at any time from Settings. To request deletion of your account or stored data, contact <a href="mailto:kewalaka@gmail.com">kewalaka@gmail.com</a>.</p>

      <footer>
        <a href="/">Back to Recipe Lab</a>
        <a href="/terms">Terms of Service</a>
      </footer>
    </div>
  </main>
</body>
</html>
`

const termsOfServiceHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>Terms of Service — Recipe Lab</title>
  <style>` + legalPageStyle + `</style>
</head>
<body>
  <main>
    <div class="card">
      <h1>Terms of Service</h1>
      <p class="meta">Recipe Lab (recipelab.eat) &middot; Last updated: December 2026</p>

      <h2>1. Private Household Service</h2>
      <p>Recipe Lab (<a href="https://recipelab.eat">https://recipelab.eat</a>) is a private, non-commercial household application. Access is by invitation only via an administrator-maintained email allowlist.</p>

      <h2>2. Your Content</h2>
      <p>You retain ownership of the recipes, notes, meal logs, and photos you add to Recipe Lab. When importing recipes from public web URLs, you are responsible for using the imported content for personal, non-commercial household use.</p>

      <h2>3. Acceptable Use</h2>
      <p>Do not attempt to bypass authentication, probe or disrupt the service, or upload unlawful content. The operator may revoke access for any account at any time.</p>

      <h2>4. Availability &amp; Disclaimer</h2>
      <p>Recipe Lab is provided on an &ldquo;as is&rdquo; and &ldquo;as available&rdquo; basis without warranties of any kind. While backups are maintained, you are encouraged to use the built-in JSON export in Settings for your own archival copies.</p>

      <h2>5. Contact</h2>
      <p>Questions about these terms can be directed to <a href="mailto:kewalaka@gmail.com">kewalaka@gmail.com</a>.</p>

      <footer>
        <a href="/">Back to Recipe Lab</a>
        <a href="/privacy">Privacy Policy</a>
      </footer>
    </div>
  </main>
</body>
</html>
`

func (s *Server) handlePrivacyPolicy(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(privacyPolicyHTML))
}

func (s *Server) handleTermsOfService(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(termsOfServiceHTML))
}
