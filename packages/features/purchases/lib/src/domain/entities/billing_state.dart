/// Indian states and union territories exactly as Google Play's
/// externalTransactions API accepts them for `userTaxAddress.administrativeArea`
/// (required for India). Read from the API reference on 30 Nov 2026.
abstract final class IndianBillingStates {
  static const values = [
    'ANDAMAN AND NICOBAR ISLANDS',
    'ANDHRA PRADESH',
    'ARUNACHAL PRADESH',
    'ASSAM',
    'BIHAR',
    'CHANDIGARH',
    'CHHATTISGARH',
    'DADRA AND NAGAR HAVELI',
    'DADRA AND NAGAR HAVELI AND DAMAN AND DIU',
    'DAMAN AND DIU',
    'DELHI',
    'GOA',
    'GUJARAT',
    'HARYANA',
    'HIMACHAL PRADESH',
    'JAMMU AND KASHMIR',
    'JHARKHAND',
    'KARNATAKA',
    'KERALA',
    'LADAKH',
    'LAKSHADWEEP',
    'MADHYA PRADESH',
    'MAHARASHTRA',
    'MANIPUR',
    'MEGHALAYA',
    'MIZORAM',
    'NAGALAND',
    'ODISHA',
    'PUDUCHERRY',
    'PUNJAB',
    'RAJASTHAN',
    'SIKKIM',
    'TAMIL NADU',
    'TELANGANA',
    'TRIPURA',
    'UTTAR PRADESH',
    'UTTARAKHAND',
    'WEST BENGAL',
  ];

  /// "TAMIL NADU" → "Tamil Nadu" (and keeps "and" lower case).
  static String label(String value) => value
      .split(' ')
      .map((w) => w == 'AND' ? 'and' : w[0] + w.substring(1).toLowerCase())
      .join(' ');
}
