import 'package:bloc/bloc.dart';
import 'package:dashuri_core/dashuri_core.dart';
import 'package:equatable/equatable.dart';

import '../domain/entities/call_session.dart';
import '../domain/usecases/get_available_diamonds.dart';
import '../domain/usecases/get_call.dart';

sealed class CallSummaryState extends Equatable {
  const CallSummaryState();

  @override
  List<Object?> get props => [];
}

final class CallSummaryLoading extends CallSummaryState {
  const CallSummaryLoading();
}

final class CallSummaryFailed extends CallSummaryState {
  const CallSummaryFailed(this.failure);

  final Failure failure;

  @override
  List<Object?> get props => [failure];
}

/// The server hasn't closed the call yet (an End sent while offline is
/// still on its way), so its bill isn't final. The cubit keeps checking.
final class CallSummaryFinalising extends CallSummaryState {
  const CallSummaryFinalising(this.session);

  /// The call as the server last saw it (still open).
  final CallSession session;

  @override
  List<Object?> get props => [session];
}

final class CallSummaryLoaded extends CallSummaryState {
  const CallSummaryLoaded(this.session, {this.balance});

  final CallSession session;

  /// Customer's remaining Diamonds, when the wallet could be read.
  final int? balance;

  @override
  List<Object?> get props => [session, balance];
}

/// Delays between checks while the server hasn't closed the call: an End
/// sent offline arrives once the phone reconnects. After the list runs out
/// the last delay repeats.
const defaultSummaryRecheckDelays = [
  Duration(seconds: 2),
  Duration(seconds: 3),
  Duration(seconds: 5),
  Duration(seconds: 5),
  Duration(seconds: 10),
];

/// V08–V10, V14, V18: the server's final view of a call. Never shows a call
/// the server still has open: that bill isn't final (it showed 0 s after an
/// offline hang-up).
// Not final: page tests mock it.
class CallSummaryCubit extends Cubit<CallSummaryState> {
  CallSummaryCubit({
    required GetCall getCall,
    required GetAvailableDiamonds getBalance,
    List<Duration> recheckDelays = defaultSummaryRecheckDelays,
  }) : _getCall = getCall,
       _getBalance = getBalance,
       _delays = recheckDelays,
       super(const CallSummaryLoading());

  final GetCall _getCall;
  final GetAvailableDiamonds _getBalance;
  final List<Duration> _delays;

  /// Bumped by every [load]; an older loop stops when it sees a newer one.
  int _run = 0;

  Future<void> load(String callId) async {
    final run = ++_run;
    emit(const CallSummaryLoading());
    for (var attempt = 0; ; attempt++) {
      final result = await _getCall(callId);
      if (isClosed || run != _run) return;
      switch (result) {
        case Success(:final value) when value.phase.isTerminal:
          int? balance;
          if (value.role == CallRole.caller && !value.isFreeCall) {
            final b = await _getBalance(const NoInput());
            if (b case Success(:final value)) balance = value;
          }
          if (isClosed || run != _run) return;
          emit(CallSummaryLoaded(value, balance: balance));
          return;
        case Success(:final value):
          emit(CallSummaryFinalising(value));
        case Err(:final failure):
          // Offline while finalising: keep waiting for the network.
          if (state is! CallSummaryFinalising) {
            emit(CallSummaryFailed(failure));
            return;
          }
      }
      if (_delays.isEmpty) return;
      await Future<void>.delayed(
        _delays[attempt < _delays.length ? attempt : _delays.length - 1],
      );
      if (isClosed || run != _run) return;
    }
  }
}
