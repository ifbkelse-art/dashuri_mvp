import { describe, expect, it } from 'vitest';
import { company } from './lib/company';
// @ts-expect-error plain .mjs without types
import { site } from '../../website/src/site.mjs';

describe('footer company details match the public website', () => {
  it('same operator, address, phone, email and grievance officer', () => {
    expect(company.operatorName).toBe(site.operatorName);
    expect(company.registeredAddress).toBe(site.registeredAddress);
    expect(company.supportPhone).toBe(site.supportPhone);
    expect(company.supportEmail).toBe(site.supportEmail);
    expect(company.grievanceOfficer).toBe(site.grievanceOfficer);
  });
});
