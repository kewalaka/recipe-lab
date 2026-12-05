import { FormEvent, useState } from 'react';
import { BookOpen, CheckCircle2, GitCompareArrows, Sparkles } from 'lucide-react';
import { submitPreviewRequest } from '../api';

interface LandingViewProps {
  signedOut?: boolean;
}

function DutchOvenMark({ className = 'w-8 h-8' }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 120 120"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      aria-hidden="true"
      className={className}
    >
      <rect width="120" height="120" rx="28" fill="#FAF7F2" stroke="#E7E0D6" strokeWidth="3" />
      {/* Rising steam */}
      <path
        d="M44 41C41 35 45 29 43 23"
        stroke="#C4633E"
        strokeWidth="4.5"
        strokeLinecap="round"
        opacity="0.75"
      />
      <path
        d="M60 38C57 31 62 25 60 18"
        stroke="#C4633E"
        strokeWidth="4.5"
        strokeLinecap="round"
      />
      <path
        d="M76 41C73 35 77 29 75 23"
        stroke="#C4633E"
        strokeWidth="4.5"
        strokeLinecap="round"
        opacity="0.75"
      />
      {/* Lid knob & domed lid */}
      <rect x="52" y="45" width="16" height="6" rx="3" fill="#292524" />
      <path
        d="M27 60C27 52 42 49 60 49C78 49 93 52 93 60H27Z"
        fill="#D4734D"
      />
      {/* Side handles */}
      <path d="M18 65H28" stroke="#292524" strokeWidth="6" strokeLinecap="round" />
      <path d="M92 65H102" stroke="#292524" strokeWidth="6" strokeLinecap="round" />
      {/* Pot body */}
      <path
        d="M28 63H92V79C92 90 83 98 72 98H48C37 98 28 90 28 79V63Z"
        fill="#C4633E"
      />
      {/* Subtle highlight */}
      <path
        d="M37 72V79C37 85 41 89 47 89"
        stroke="#FAF7F2"
        strokeWidth="3.5"
        strokeLinecap="round"
        opacity="0.35"
      />
    </svg>
  );
}

function GoogleIcon() {
  return (
    <svg className="w-4 h-4" viewBox="0 0 24 24" aria-hidden="true">
      <path
        fill="#4285F4"
        d="M23.49 12.27c0-.79-.07-1.54-.2-2.27H12v4.3h6.45a5.52 5.52 0 0 1-2.4 3.62v3h3.88c2.27-2.09 3.56-5.17 3.56-8.65z"
      />
      <path
        fill="#34A853"
        d="M12 24c3.24 0 5.95-1.07 7.93-2.9l-3.88-3c-1.07.72-2.45 1.15-4.05 1.15-3.12 0-5.76-2.11-6.7-4.94H1.3v3.1A12 12 0 0 0 12 24z"
      />
      <path
        fill="#FBBC05"
        d="M5.3 14.31A7.2 7.2 0 0 1 4.92 12c0-.8.14-1.58.38-2.31V6.59H1.3A12 12 0 0 0 0 12c0 1.94.46 3.77 1.3 5.41l4-3.1z"
      />
      <path
        fill="#EA4335"
        d="M12 4.75c1.76 0 3.34.61 4.58 1.8l3.44-3.44C17.95 1.19 15.24 0 12 0A12 12 0 0 0 1.3 6.59l4 3.1c.94-2.83 3.58-4.94 6.7-4.94z"
      />
    </svg>
  );
}

export function LandingView({ signedOut = false }: LandingViewProps) {
  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const [referralCode, setReferralCode] = useState('');
  const [website, setWebsite] = useState(''); // honeypot
  const [submitting, setSubmitting] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      await submitPreviewRequest({
        name: name.trim(),
        email: email.trim(),
        referral_code: referralCode.trim() || undefined,
        website: website || undefined,
      });
      setSubmitted(true);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Could not send your request. Please try again.');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="min-h-screen bg-[#FAF7F2] text-stone-900 flex flex-col">
      {/* Header */}
      <header className="max-w-5xl w-full mx-auto px-6 pt-6 pb-4 flex items-center justify-between">
        <div className="flex items-center gap-2.5">
          <DutchOvenMark className="w-9 h-9" />
          <span className="text-lg font-semibold tracking-tight text-stone-900">Recipe Lab</span>
        </div>
        <div className="flex items-center gap-3">
          <a
            href="#request-preview"
            className="hidden sm:inline-block text-sm font-medium text-stone-600 hover:text-stone-900 transition-colors"
          >
            Request preview
          </a>
          <a
            href="/api/auth/login"
            className="inline-flex items-center justify-center rounded-full bg-stone-900 px-4 py-2 text-sm font-medium text-white hover:bg-stone-800 transition-colors"
          >
            Sign in
          </a>
        </div>
      </header>

      <main className="flex-1 max-w-5xl w-full mx-auto px-6 pt-8 pb-20 space-y-16">
        {signedOut && (
          <div
            role="status"
            className="max-w-xl mx-auto rounded-2xl bg-white px-5 py-3.5 text-center text-sm text-stone-600 ring-1 ring-stone-200/80"
          >
            You&apos;ve signed out. Your session has ended and local household data has been cleared.
          </div>
        )}

        {/* Hero */}
        <section className="max-w-2xl mx-auto text-center space-y-6 pt-4 sm:pt-8">
          <span className="inline-flex items-center gap-2 rounded-full bg-[#F3E8E1] px-3.5 py-1 text-xs font-semibold tracking-wide text-[#9A4324]">
            Private Household Preview
          </span>
          <h1 className="text-4xl sm:text-5xl font-semibold tracking-tight text-stone-900 leading-[1.1]">
            Your household recipe book.
          </h1>
          <p className="text-base sm:text-lg text-stone-600 leading-relaxed max-w-xl mx-auto">
            Store your favourite recipes, track kitchen experiments, and make plans for what&apos;s
            next.
          </p>
          <div className="pt-2 flex flex-col sm:flex-row items-center justify-center gap-3">
            <a
              href="/api/auth/login"
              className="w-full sm:w-auto inline-flex items-center justify-center gap-2.5 rounded-full bg-stone-900 px-6 py-3 text-sm font-medium text-white hover:bg-stone-800 transition-colors shadow-sm"
            >
              <GoogleIcon />
              Sign in with Google
            </a>
            <a
              href="#request-preview"
              className="w-full sm:w-auto inline-flex items-center justify-center rounded-full bg-white px-6 py-3 text-sm font-medium text-stone-800 ring-1 ring-stone-300/90 hover:bg-stone-50 transition-colors"
            >
              Request private preview
            </a>
          </div>
          <p className="text-xs text-stone-400">
            Currently invite-only for preview households.
          </p>
        </section>

        {/* Three Pillars */}
        <section aria-label="Features" className="grid grid-cols-1 md:grid-cols-3 gap-5">
          <div className="bg-white rounded-2xl p-6 ring-1 ring-stone-200/80 space-y-3">
            <div className="w-10 h-10 rounded-xl bg-[#F3E8E1] text-[#C4633E] flex items-center justify-center">
              <BookOpen className="w-5 h-5" />
            </div>
            <h2 className="text-base font-semibold text-stone-900">
              Your recipes, front and centre
            </h2>
            <p className="text-sm text-stone-600 leading-relaxed">
              The recipe is the star. Collect inspirations and combine ideas into your own version.
              Every recipe is clear and searchable.
            </p>
          </div>

          <div className="bg-white rounded-2xl p-6 ring-1 ring-stone-200/80 space-y-3">
            <div className="w-10 h-10 rounded-xl bg-[#F3E8E1] text-[#C4633E] flex items-center justify-center">
              <GitCompareArrows className="w-5 h-5" />
            </div>
            <h2 className="text-base font-semibold text-stone-900">Ideas &amp; kitchen tweaks</h2>
            <p className="text-sm text-stone-600 leading-relaxed">
              Track kitchen experiments and show changes side-by-side. Remember what worked and
              what didn&apos;t, or make a permanent recipe variation.
            </p>
          </div>

          <div className="bg-white rounded-2xl p-6 ring-1 ring-stone-200/80 space-y-3">
            <div className="w-10 h-10 rounded-xl bg-[#F3E8E1] text-[#C4633E] flex items-center justify-center">
              <Sparkles className="w-5 h-5" />
            </div>
            <h2 className="text-base font-semibold text-stone-900">AI-assisted capture</h2>
            <p className="text-sm text-stone-600 leading-relaxed">
              Paste a URL or messy notes and turn them into clean ingredients and methods,
              converted to your preferred measuring units.
            </p>
          </div>
        </section>

        {/* Request Private Preview */}
        <section
          id="request-preview"
          className="max-w-xl mx-auto bg-white rounded-3xl p-7 sm:p-9 ring-1 ring-stone-200/80 shadow-xs"
        >
          {submitted ? (
            <div className="text-center space-y-3 py-4">
              <div className="w-11 h-11 rounded-full bg-emerald-50 text-emerald-700 flex items-center justify-center mx-auto">
                <CheckCircle2 className="w-6 h-6" />
              </div>
              <h2 className="text-xl font-semibold tracking-tight text-stone-900">
                You&apos;re on the list
              </h2>
              <p className="text-sm text-stone-600 max-w-sm mx-auto leading-relaxed">
                Thanks, {name.trim() || 'friend'}. We&apos;ve saved your private preview request
                and will be in touch when a spot opens up.
              </p>
            </div>
          ) : (
            <div className="space-y-6">
              <div className="space-y-1.5">
                <h2 className="text-xl font-semibold tracking-tight text-stone-900">
                  Request private preview
                </h2>
                <p className="text-sm text-stone-500">
                  Interested in trying Recipe Lab with your household? Leave your details below.
                </p>
              </div>

              <form onSubmit={handleSubmit} className="space-y-4">
                <div className="space-y-1.5">
                  <label htmlFor="preview-name" className="block text-sm font-medium text-stone-700">
                    Name
                  </label>
                  <input
                    id="preview-name"
                    name="name"
                    type="text"
                    required
                    maxLength={120}
                    autoComplete="name"
                    placeholder="Alex Rivera"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    className="w-full rounded-xl border border-stone-200 bg-[#FAF7F2]/60 px-3.5 py-2.5 text-sm text-stone-900 placeholder:text-stone-400 focus:border-stone-400 focus:bg-white focus:outline-none transition-colors"
                  />
                </div>

                <div className="space-y-1.5">
                  <label htmlFor="preview-email" className="block text-sm font-medium text-stone-700">
                    Email
                  </label>
                  <input
                    id="preview-email"
                    name="email"
                    type="email"
                    required
                    maxLength={254}
                    autoComplete="email"
                    placeholder="alex@example.com"
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                    className="w-full rounded-xl border border-stone-200 bg-[#FAF7F2]/60 px-3.5 py-2.5 text-sm text-stone-900 placeholder:text-stone-400 focus:border-stone-400 focus:bg-white focus:outline-none transition-colors"
                  />
                </div>

                <div className="space-y-1.5">
                  <label
                    htmlFor="preview-referral"
                    className="block text-sm font-medium text-stone-700"
                  >
                    Referral code <span className="text-stone-400 font-normal">(optional)</span>
                  </label>
                  <input
                    id="preview-referral"
                    name="referral_code"
                    type="text"
                    maxLength={64}
                    placeholder="e.g. KITCHEN-FRIENDS"
                    value={referralCode}
                    onChange={(e) => setReferralCode(e.target.value)}
                    className="w-full rounded-xl border border-stone-200 bg-[#FAF7F2]/60 px-3.5 py-2.5 text-sm text-stone-900 placeholder:text-stone-400 focus:border-stone-400 focus:bg-white focus:outline-none transition-colors"
                  />
                </div>

                {/* Honeypot field hidden from human users */}
                <div className="sr-only" aria-hidden="true">
                  <label htmlFor="preview-website">Website</label>
                  <input
                    id="preview-website"
                    name="website"
                    type="text"
                    tabIndex={-1}
                    autoComplete="off"
                    value={website}
                    onChange={(e) => setWebsite(e.target.value)}
                  />
                </div>

                {error && (
                  <p role="alert" className="text-sm text-red-700 bg-red-50 rounded-xl px-3.5 py-2.5 border border-red-200">
                    {error}
                  </p>
                )}

                <button
                  type="submit"
                  disabled={submitting}
                  className="w-full rounded-full bg-[#C4633E] px-5 py-2.5 text-sm font-medium text-white hover:bg-[#AE5432] disabled:opacity-60 transition-colors cursor-pointer"
                >
                  {submitting ? 'Sending request…' : 'Request access'}
                </button>
              </form>
            </div>
          )}
        </section>
      </main>

      {/* Footer */}
      <footer className="max-w-5xl w-full mx-auto px-6 py-8 border-t border-stone-200/70 flex flex-col sm:flex-row items-center justify-between gap-3 text-xs text-stone-400">
        <span>Recipe Lab</span>
        <div className="flex items-center gap-5">
          <a href="/privacy" className="hover:text-stone-600 underline underline-offset-2">
            Privacy Policy
          </a>
          <a href="/terms" className="hover:text-stone-600 underline underline-offset-2">
            Terms of Service
          </a>
        </div>
      </footer>
    </div>
  );
}
