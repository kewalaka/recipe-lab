import { FormEvent, useEffect, useState } from 'react';
import { Check, Download, LogOut } from 'lucide-react';
import {
  downloadBackupExport,
  getSettings,
  InstanceSettings,
  logout,
  updateSettings,
} from '../api';

const COMMON_TIMEZONES = [
  'Pacific/Auckland',
  'Pacific/Chatham',
  'Australia/Sydney',
  'Australia/Melbourne',
  'Australia/Brisbane',
  'Australia/Perth',
  'Asia/Tokyo',
  'Asia/Singapore',
  'Europe/London',
  'America/New_York',
  'America/Los_Angeles',
  'UTC',
];

interface SettingsViewProps {
  settings: InstanceSettings | null;
  onSettingsChange: (next: InstanceSettings) => void;
}

export function SettingsView({ settings, onSettingsChange }: SettingsViewProps) {
  const [cookbookTitle, setCookbookTitle] = useState(settings?.cookbook_title ?? '');
  const [timezone, setTimezone] = useState(settings?.timezone ?? '');
  const [loading, setLoading] = useState(!settings);
  const [saving, setSaving] = useState(false);
  const [savedNotice, setSavedNotice] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [exporting, setExporting] = useState(false);
  const [exportError, setExportError] = useState<string | null>(null);

  const [signingOut, setSigningOut] = useState(false);
  const [signedOut, setSignedOut] = useState(false);

  useEffect(() => {
    if (settings) {
      setCookbookTitle(settings.cookbook_title);
      setTimezone(settings.timezone);
      setLoading(false);
      return;
    }
    let cancelled = false;
    setLoading(true);
    getSettings()
      .then((loaded) => {
        if (!cancelled) {
          setCookbookTitle(loaded.cookbook_title);
          setTimezone(loaded.timezone);
          onSettingsChange(loaded);
          setLoading(false);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : 'Could not load settings');
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [settings, onSettingsChange]);

  const handleSave = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError(null);
    setSavedNotice(false);
    try {
      const updated = await updateSettings({
        cookbook_title: cookbookTitle.trim(),
        timezone: timezone.trim(),
      });
      setCookbookTitle(updated.cookbook_title);
      setTimezone(updated.timezone);
      onSettingsChange(updated);
      setSavedNotice(true);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Could not save settings');
    } finally {
      setSaving(false);
    }
  };

  const handleExport = async () => {
    setExporting(true);
    setExportError(null);
    try {
      await downloadBackupExport();
    } catch (err: unknown) {
      setExportError(err instanceof Error ? err.message : 'Could not export backup');
    } finally {
      setExporting(false);
    }
  };

  const handleSignOut = async () => {
    setSigningOut(true);
    setError(null);
    try {
      await logout();
      setSignedOut(true);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Could not sign out');
    } finally {
      setSigningOut(false);
    }
  };

  return (
    <section className="space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">Settings</h1>
        <p className="text-sm text-stone-500 mt-0.5">
          Personalise your household cookbook, timezone, and backups.
        </p>
      </div>

      {loading ? (
        <div className="bg-white rounded-2xl p-8 ring-1 ring-stone-200/80 text-sm text-stone-500">
          Loading settings...
        </div>
      ) : (
        <>
          <form
            onSubmit={handleSave}
            className="bg-white rounded-2xl p-6 ring-1 ring-stone-200/80 space-y-5"
          >
            <h2 className="text-base font-semibold text-stone-900">Household instance</h2>

            {error && (
              <div
                role="alert"
                className="rounded-xl bg-red-50 border border-red-200 px-4 py-3 text-sm text-red-800"
              >
                {error}
              </div>
            )}

            {savedNotice && (
              <div
                role="status"
                className="inline-flex items-center gap-1.5 rounded-xl bg-emerald-50 border border-emerald-200 px-3.5 py-2 text-sm text-emerald-800"
              >
                <Check className="w-4 h-4" />
                Settings saved
              </div>
            )}

            <div className="space-y-4">
              <div>
                <label
                  htmlFor="settings-cookbook-title"
                  className="block text-sm font-medium text-stone-700 mb-1"
                >
                  Cookbook title
                </label>
                <input
                  id="settings-cookbook-title"
                  type="text"
                  required
                  value={cookbookTitle}
                  onChange={(e) => {
                    setCookbookTitle(e.target.value);
                    setSavedNotice(false);
                  }}
                  placeholder="Recipe Lab"
                  className="w-full rounded-xl border border-stone-200 px-3.5 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15"
                />
              </div>

              <div>
                <label
                  htmlFor="settings-timezone"
                  className="block text-sm font-medium text-stone-700 mb-1"
                >
                  Household timezone
                </label>
                <input
                  id="settings-timezone"
                  type="text"
                  list="iana-timezone-options"
                  required
                  value={timezone}
                  onChange={(e) => {
                    setTimezone(e.target.value);
                    setSavedNotice(false);
                  }}
                  placeholder="Pacific/Auckland"
                  className="w-full rounded-xl border border-stone-200 px-3.5 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15"
                />
                <datalist id="iana-timezone-options">
                  {COMMON_TIMEZONES.map((tz) => (
                    <option key={tz} value={tz} />
                  ))}
                </datalist>
                <p className="text-xs text-stone-400 mt-1">
                  IANA timezone identifier used for Upcoming Planned meal date cutoffs (e.g.{' '}
                  <code>Pacific/Auckland</code>).
                </p>
              </div>
            </div>

            <div className="flex justify-end pt-1">
              <button
                type="submit"
                disabled={saving}
                className="rounded-full bg-stone-900 px-5 py-2 text-sm font-medium text-white hover:bg-stone-800 disabled:opacity-50 cursor-pointer"
              >
                {saving ? 'Saving...' : 'Save Settings'}
              </button>
            </div>
          </form>

          {/* Data Export */}
          <div className="bg-white rounded-2xl p-6 ring-1 ring-stone-200/80 space-y-3">
            <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
              <div>
                <h2 className="text-base font-semibold text-stone-900">Data backup</h2>
                <p className="text-sm text-stone-500 mt-0.5">
                  Download a portable JSON backup of your settings, Recipes, Recipe Versions,
                  Sources, tags, and Meal Entries.
                </p>
              </div>
              <button
                type="button"
                onClick={handleExport}
                disabled={exporting}
                className="inline-flex items-center justify-center gap-2 shrink-0 rounded-full bg-stone-100 px-4 py-2.5 text-sm font-medium text-stone-900 hover:bg-stone-200 disabled:opacity-50 transition-colors cursor-pointer"
              >
                <Download className="w-4 h-4" />
                {exporting ? 'Preparing backup...' : 'Download JSON backup'}
              </button>
            </div>
            {exportError && (
              <p role="alert" className="text-sm text-red-700">
                {exportError}
              </p>
            )}
          </div>

          {/* Account / Sign out */}
          <div className="bg-white rounded-2xl p-6 ring-1 ring-stone-200/80 flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div>
              <h2 className="text-base font-semibold text-stone-900">Session</h2>
              <p className="text-sm text-stone-500 mt-0.5">
                {signedOut
                  ? 'Session cookie cleared. Sign in again with Google when ready.'
                  : 'Sign out of this tablet or browser session.'}
              </p>
            </div>
            <button
              type="button"
              onClick={handleSignOut}
              disabled={signingOut}
              className="inline-flex items-center justify-center gap-2 shrink-0 rounded-full border border-stone-200 px-4 py-2.5 text-sm font-medium text-stone-700 hover:bg-stone-100 disabled:opacity-50 transition-colors cursor-pointer"
            >
              <LogOut className="w-4 h-4" />
              {signingOut ? 'Signing out...' : 'Sign out'}
            </button>
          </div>
        </>
      )}
    </section>
  );
}
