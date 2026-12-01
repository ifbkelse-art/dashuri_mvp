import 'package:dashuri_core/dashuri_core.dart';
import 'package:dashuri_network/dashuri_network.dart';
import 'package:test/test.dart';

void main() {
  test('business rule keeps the field reasons (chat guidelines)', () {
    final f = failureFromProblem(409, {
      'code': 'business_rule',
      'rule': 'message_rejected',
      'errors': [
        {'field': 'body', 'reason': 'community_guidelines'},
      ],
    });
    expect(f, isA<BusinessRuleFailure>());
    f as BusinessRuleFailure;
    expect(f.code, 'message_rejected');
    expect(f.fieldErrors, {'body': 'community_guidelines'});
  });
}
