// Site-wide settings. Change contact and company details HERE only; every
// page reads them.
//
// PRODUCTION GATE: `node check.mjs --production` (the Netlify build) fails
// while any field in `required` below is empty. Indian law requires these
// to be published before launch:
//   * operatorName, registeredAddress, supportPhone: Consumer Protection
//     (E-Commerce) Rules, 2020, Rule 4(1) and 4(4).
//   * grievanceOfficer: IT (Intermediary Guidelines) Rules, 2021, Rule 3(2),
//     and E-Commerce Rules, Rule 4(4). Must be a named person in India.
//   * jurisdictionCity: the courts named in the Terms of Service.
export const site = {
  name: 'Dashuri',
  tagline: 'Real conversations, face to face.',

  // Founder, 25 Nov 2026.
  supportEmail: 'contact.dashuri@gmail.com',
  // Grievances use the same mailbox; a separate one is better later.
  grievanceEmail: 'contact.dashuri@gmail.com',

  // Legal name of the business that operates Dashuri, exactly as on its
  // registration (e.g. "Firstname Lastname, proprietor of BK Enterprises",
  // or "XYZ Private Limited"). This is the Data Fiduciary under DPDP.
  // Founder, 25 Nov 2026: Dashuri is a brand of BK Enterprises.
  operatorName: 'BK Enterprises',
  // Full postal address of the operator's principal place of business,
  // exactly as on the GST registration (founder, 1 Dec 2026: Razorpay and
  // Google compare it).
  registeredAddress: '12G22C, Dindigul Palani Main Road, Ayakudi, Dindigul, Tamil Nadu 624613, India',
  // Udyam registration number of the operator (shown on the About page).
  udyam: 'UDYAM-TN-06-0112826',
  // Customer care phone number (E-Commerce Rules require one).
  supportPhone: '04545-295 719',
  // Name and designation of the Grievance Officer (a person, in India).
  grievanceOfficer: 'Balakumaaran Bharathiyar, Founder & Chief Executive Officer',
  // City whose courts have jurisdiction (normally where the operator is).
  // Not given by the founder: Ayakudi is in Palani taluk, Dindigul district.
  jurisdictionCity: 'Palani, Tamil Nadu',

  // Google Play listing. Dashuri was approved for Google Play production
  // and went live on 12 Dec 2026 (package com.bkenterprises.dashuri).
  // Emptying this turns every download button back into "Coming soon".
  playStoreUrl: 'https://play.google.com/store/apps/details?id=com.bkenterprises.dashuri',
  // Absolute origin of the live site (canonical links, sitemap). Founder,
  // 10 Dec 2026: dashuri.in is the primary domain; www redirects to it.
  origin: 'https://dashuri.in',
  // Support host: every path redirects to the Contact page.
  helpHost: 'help.dashuri.in',

  // Policy version shown on every policy page. Bump both on any change and
  // tell users in the app (Terms §17).
  policyVersion: '1.4',
  // 1.3: direct Razorpay payments, refund-on-request terms, Razorpay and
  // Firebase as processors. 1.4: Google Play only; website (Razorpay)
  // payments paused, earlier ones still honoured. Set to the day it goes live.
  effectiveDate: '10 December 2026',
};

export const required = ['operatorName', 'registeredAddress', 'supportPhone', 'grievanceOfficer', 'jurisdictionCity'];
