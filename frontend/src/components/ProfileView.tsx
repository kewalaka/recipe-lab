import { FormEvent, useEffect, useRef, useState } from 'react';
import { Check } from 'lucide-react';
import { getMe, HouseholdMember, updateProfile } from '../api';

interface ProfileViewProps {
  member: HouseholdMember | null;
  onMemberChange: (next: HouseholdMember) => void;
}

export function ProfileView({ member, onMemberChange }: ProfileViewProps) {
  const [displayName, setDisplayName] = useState(member?.display_name ?? '');
  const [wakeLockDefault, setWakeLockDefault] = useState(member?.wake_lock_default ?? true);
  const [email, setEmail] = useState(member?.email ?? '');
  const [loading, setLoading] = useState(!member);
  const [saving, setSaving] = useState(false);
  const [savedNotice, setSavedNotice] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const onMemberChangeRef = useRef(onMemberChange);
  onMemberChangeRef.current = onMemberChange;

  useEffect(() => {
    if (member) {
      setDisplayName(member.display_name);
      setWakeLockDefault(member.wake_lock_default);
      setEmail(member.email);
      setLoading(false);
      return;
    }
    let cancelled = false;
    setLoading(true);
    getMe()
      .then((loaded) => {
        if (!cancelled) {
          setDisplayName(loaded.display_name);
          setWakeLockDefault(loaded.wake_lock_default);
          setEmail(loaded.email);
          onMemberChangeRef.current(loaded);
          setLoading(false);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : 'Could not load profile');
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [member]);

  const handleSave = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError(null);
    setSavedNotice(false);
    try {
      const updated = await updateProfile({
        display_name: displayName.trim(),
        wake_lock_default: wakeLockDefault,
      });
      setDisplayName(updated.display_name);
      setWakeLockDefault(updated.wake_lock_default);
      setEmail(updated.email);
      onMemberChange(updated);
      setSavedNotice(true);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Could not save profile');
    } finally {
      setSaving(false);
    }
  };

  return (
    <section className="space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">Profile</h1>
        <p className="text-sm text-stone-500 mt-0.5">
          Your display name for meal attribution and Cook Mode tablet preferences.
        </p>
      </div>

      {loading ? (
        <div className="bg-white rounded-2xl p-8 ring-1 ring-stone-200/80 text-sm text-stone-500">
          Loading profile...
        </div>
      ) : (
        <form
          onSubmit={handleSave}
          className="bg-white rounded-2xl p-6 ring-1 ring-stone-200/80 space-y-5"
        >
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
              Profile saved
            </div>
          )}

          <div className="space-y-4">
            {email && (
              <div>
                <span className="block text-xs font-medium uppercase tracking-wide text-stone-400">
                  Signed in as
                </span>
                <p className="text-sm font-medium text-stone-700 mt-0.5">{email}</p>
              </div>
            )}

            <div>
              <label
                htmlFor="profile-display-name"
                className="block text-sm font-medium text-stone-700 mb-1"
              >
                Display name
              </label>
              <input
                id="profile-display-name"
                type="text"
                required
                value={displayName}
                onChange={(e) => {
                  setDisplayName(e.target.value);
                  setSavedNotice(false);
                }}
                placeholder="Your name"
                className="w-full rounded-xl border border-stone-200 px-3.5 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-stone-900/15"
              />
              <p className="text-xs text-stone-400 mt-1">
                Used when logging cooked Meal Entries and experiments.
              </p>
            </div>

            <div className="pt-2 border-t border-stone-100">
              <label
                htmlFor="profile-wake-lock"
                className="flex items-start justify-between gap-4 cursor-pointer"
              >
                <div>
                  <span className="block text-sm font-medium text-stone-800">
                    Keep screen awake in Cook Mode by default
                  </span>
                  <span className="block text-xs text-stone-500 mt-0.5">
                    Initialises the Screen Wake Lock toggle when you launch Cook Mode on a tablet.
                  </span>
                </div>
                <input
                  id="profile-wake-lock"
                  type="checkbox"
                  checked={wakeLockDefault}
                  onChange={(e) => {
                    setWakeLockDefault(e.target.checked);
                    setSavedNotice(false);
                  }}
                  className="mt-1 h-4 w-4 rounded border-stone-300 text-stone-900 focus:ring-stone-900 cursor-pointer"
                />
              </label>
            </div>
          </div>

          <div className="flex justify-end pt-1">
            <button
              type="submit"
              disabled={saving}
              className="rounded-full bg-stone-900 px-5 py-2 text-sm font-medium text-white hover:bg-stone-800 disabled:opacity-50 cursor-pointer"
            >
              {saving ? 'Saving...' : 'Save Profile'}
            </button>
          </div>
        </form>
      )}
    </section>
  );
}
