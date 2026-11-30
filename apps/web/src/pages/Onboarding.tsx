import { useState, type FormEvent } from 'react';
import { useAuth } from '../auth/AuthContext';
import { describeError } from '../lib/api';
import { RULES_VERSION, type City } from '../lib/types';
import { useLoad } from '../lib/useLoad';

function Step({ title, lead, children }: { title: string; lead?: string; children: React.ReactNode }) {
  return (
    <main className="signin">
      <div className="card signin-box">
        <h1 className="serif">{title}</h1>
        {lead && <p className="muted">{lead}</p>}
        {children}
      </div>
    </main>
  );
}

/** A10: the 18+ gate. The server decides eligibility; the date is only sent once. */
export function AgeGate({ onDone }: { onDone: () => void }) {
  const { api, signOut } = useAuth();
  const [dob, setDob] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const max = new Date().toISOString().slice(0, 10);

  async function submit(e: FormEvent) {
    e.preventDefault(); setBusy(true); setErr(null);
    try {
      const s = await api.declareAge(dob);
      if (!s.eligible) setErr('Dashuri is only for adults aged 18 or older, so we cannot create your account.');
      else onDone();
    } catch (x) { setErr(describeError(x)); } finally { setBusy(false); }
  }
  return (
    <Step title="Confirm your age" lead="Dashuri is only for adults. Enter your date of birth.">
      <form className="stack" onSubmit={submit}>
        <label>Date of birth<input type="date" max={max} value={dob} onChange={(e) => setDob(e.target.value)} required /></label>
        {err && <div className="banner error" role="alert">{err}</div>}
        <button className="btn" disabled={busy || !dob}>{busy ? 'Checking…' : 'Continue'}</button>
        <button type="button" className="link" onClick={() => void signOut()}>Sign out</button>
      </form>
    </Step>
  );
}

const genders: [string, string][] = [['man', 'Man'], ['woman', 'Woman'], ['non_binary', 'Non-binary'], ['prefer_not_to_say', 'Prefer not to say']];

/** A08/A11: display name and gender (city is optional and coarse). */
export function CreateProfile({ onDone }: { onDone: () => void }) {
  const { api } = useAuth();
  const [name, setName] = useState('');
  const [gender, setGender] = useState('');
  const [cityQ, setCityQ] = useState('');
  const [city, setCity] = useState<City | null>(null);
  const cities = useLoad(() => api.cities(cityQ), [api, cityQ]);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  async function submit(e: FormEvent) {
    e.preventDefault(); setBusy(true); setErr(null);
    try { await api.updateProfile({ display_name: name.trim(), gender, ...(city ? { city_id: city.id } : {}) }); onDone(); }
    catch (x) { setErr(describeError(x)); } finally { setBusy(false); }
  }
  return (
    <Step title="Create your profile" lead="This is what hosts see.">
      <form className="stack" onSubmit={submit}>
        <label>Display name<input value={name} maxLength={40} onChange={(e) => setName(e.target.value)} required /></label>
        <fieldset className="stack"><legend>Gender</legend>
          {genders.map(([v, l]) => <label key={v} className="radio"><input type="radio" name="g" checked={gender === v} onChange={() => setGender(v)} /> {l}</label>)}
        </fieldset>
        <label>City (optional)<input value={city ? `${city.name}, ${city.state}` : cityQ} onChange={(e) => { setCity(null); setCityQ(e.target.value); }} placeholder="Start typing" /></label>
        {!city && cityQ && cities.data && cities.data.items.length > 0 && (
          <ul className="list">{cities.data.items.slice(0, 5).map((c) => <li key={c.id}><button type="button" className="card row btn-plain" onClick={() => setCity(c)}>{c.name}, {c.state}</button></li>)}</ul>
        )}
        {err && <div className="banner error" role="alert">{err}</div>}
        <button className="btn" disabled={busy || !name.trim() || !gender}>{busy ? 'Saving…' : 'Continue'}</button>
      </form>
    </Step>
  );
}

const rules: [string, string][] = [
  ['Be kind and respectful', "Treat every person on a call the way you'd want to be treated."],
  ['No nudity or sexual content', 'Calls are checked for safety. Breaking this rule leads to removal.'],
  ['Keep it on Dashuri', "Don't share phone numbers, social handles or payment details."],
  ['Adults only, always', 'Report anyone who seems under 18. We act on every report.'],
];

/** A13: community rules, accepted once per rules version. */
export function CommunityRules({ onDone }: { onDone: () => void }) {
  const { api } = useAuth();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  async function accept() {
    setBusy(true); setErr(null);
    try { await api.acceptRules(RULES_VERSION); onDone(); } catch (x) { setErr(describeError(x)); } finally { setBusy(false); }
  }
  return (
    <Step title="Our promise to each other" lead="Before you start">
      <ul className="list">{rules.map(([t, b]) => <li key={t} className="card"><strong>{t}</strong><div className="muted">{b}</div></li>)}</ul>
      <p className="fine">By continuing you accept the <a href="/terms/" target="_blank" rel="noopener">Terms of Service</a>, <a href="/community-guidelines/" target="_blank" rel="noopener">Community Guidelines</a> and <a href="/privacy/" target="_blank" rel="noopener">Privacy Policy</a>.</p>
      {err && <div className="banner error" role="alert">{err}</div>}
      <button className="btn" disabled={busy} onClick={() => void accept()}>{busy ? 'Saving…' : 'I agree'}</button>
    </Step>
  );
}
