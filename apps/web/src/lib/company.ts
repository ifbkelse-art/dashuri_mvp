/** Company details shown in the app footer. Mirrors apps/website/src/site.mjs (a test keeps them equal). */
export const company = {
  name: 'Dashuri',
  operatorName: 'BK Enterprises',
  registeredAddress: '12G22C, Dindigul Palani Main Road, Ayakudi, Dindigul, Tamil Nadu 624613, India',
  supportPhone: '04545-295 719',
  supportEmail: 'contact.dashuri@gmail.com',
  grievanceOfficer: 'Balakumaaran Bharathiyar, Founder & Chief Executive Officer',
} as const;

export const policyLinks: [string, string][] = [
  ['/terms/', 'Terms of Service'], ['/privacy/', 'Privacy Policy'], ['/refunds/', 'Billing & Refunds'],
  ['/cancellation/', 'Cancellation'], ['/shipping/', 'Shipping & Delivery'], ['/community-guidelines/', 'Community Guidelines'],
  ['/child-safety/', 'Child Safety'], ['/grievance/', 'Grievance Redressal'], ['/delete-account/', 'Delete your account'],
  ['/host-agreement/', 'Host Agreement'], ['/about/', 'About us'], ['/contact/', 'Contact'],
];
