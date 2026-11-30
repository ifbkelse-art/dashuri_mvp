import { useAuth } from '../auth/AuthContext';
import { company, policyLinks } from '../lib/company';
import { resetDemo } from '../demo/DemoAuth';

/** Legal and contact information, on every page (also before sign-in), as Indian e-commerce rules and payment providers expect. */
export function LegalFooter() {
  const { api } = useAuth();
  return (
    <footer className="legal-footer">
      <nav aria-label="Legal and policies">
        {policyLinks.map(([href, label]) => <a key={href} href={href}>{label}</a>)}
      </nav>
      <p>
        {company.name} is operated by {company.operatorName}, {company.registeredAddress}. Customer care: {company.supportPhone} ·{' '}
        <a href={`mailto:${company.supportEmail}`}>{company.supportEmail}</a>. Grievance Officer: {company.grievanceOfficer}.
      </p>
      <p>© 2026 {company.name}. For adults aged 18 or older in India.{api.isDemo && <> · Sample-data preview. <button className="link" onClick={resetDemo}>Reset</button></>}</p>
    </footer>
  );
}
