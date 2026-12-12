import 'package:bloc_test/bloc_test.dart';
import 'package:dashuri_core/dashuri_core.dart';
import 'package:feature_discovery/feature_discovery.dart';
import 'package:feature_discovery/src/presentation/widgets/discovery_widgets.dart';
import 'package:flutter/material.dart' hide Page;
import 'package:flutter_bloc/flutter_bloc.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mocktail/mocktail.dart';

import '../helpers.dart';

class _Grid extends MockCubit<DiscoveryState> implements DiscoveryCubit {}

class _Header extends MockCubit<DiscoveryHeaderState>
    implements DiscoveryHeaderCubit {}

class _Profile extends MockCubit<HostProfileState>
    implements HostProfileCubit {}

class _Saved extends MockCubit<FavouriteHostsState>
    implements FavouriteHostsCubit {}

FavouriteHost saved(String id, {String availability = 'available'}) =>
    FavouriteHost(card: host(id, availability: availability), notify: true);

void main() {
  for (final MapEntry(key: name, value: size) in sizes.entries) {
    group(name, () {
      group('DiscoveryPage', () {
        Future<_Grid> pump(
          WidgetTester t,
          DiscoveryState s, {
          DiscoveryHeaderState header = const DiscoveryHeaderState(
            home: DiscoveryHome(
              displayName: 'Arjun',
              availableDiamonds: 12480,
              onlineCount: 128,
            ),
            loading: false,
          ),
          FavouriteHostsState favourites = const FavouriteHostsLoaded([]),
        }) async {
          final g = _Grid(), h = _Header(), f = _Saved();
          when(() => f.state).thenReturn(favourites);
          when(
            () => f.load(quiet: any(named: 'quiet')),
          ).thenAnswer((_) async {});
          when(() => g.state).thenReturn(s);
          when(() => h.state).thenReturn(header);
          when(g.load).thenAnswer((_) async {});
          when(g.loadMore).thenAnswer((_) async {});
          when(g.refresh).thenAnswer((_) async {});
          when(g.clearFilters).thenAnswer((_) async {});
          when(() => g.setLanguage(any())).thenAnswer((_) async {});
          await pumpPage(
            t,
            MultiBlocProvider(
              providers: [
                BlocProvider<DiscoveryCubit>.value(value: g),
                BlocProvider<DiscoveryHeaderCubit>.value(value: h),
                BlocProvider<FavouriteHostsCubit>.value(value: f),
              ],
              child: DiscoveryPage(now: DateTime(2026, 11, 21, 19)),
            ),
            size: size,
          );
          return g;
        }

        // Phase 9 accessibility: Android tap-target size and a label on
        // every tappable element.
        testWidgets('C01 meets tap-target and label guidelines', (t) async {
          final handle = t.ensureSemantics();
          await pump(
            t,
            DiscoveryStateLoaded(Page(items: [host('a'), host('b')])),
          );
          await expectLater(t, meetsGuideline(androidTapTargetGuideline));
          await expectLater(t, meetsGuideline(labeledTapTargetGuideline));
          handle.dispose();
        });

        testWidgets('saved hosts who are online show above the grid', (
          t,
        ) async {
          await pump(
            t,
            DiscoveryStateLoaded(Page(items: [host('a')])),
            favourites: FavouriteHostsLoaded([
              saved('s1'),
              saved('s2', availability: 'offline'),
            ]),
          );
          expect(find.text('Saved hosts online'), findsOneWidget);
          expect(
            find.bySemanticsLabel('Host s1, online. Open profile'),
            findsOneWidget,
          );
          expect(find.bySemanticsLabel(RegExp('Host s2')), findsNothing);
          await t.tap(find.bySemanticsLabel('Host s1, online. Open profile'));
          await t.pump();
          await t.pump(const Duration(milliseconds: 500));
          expect(find.text('route:/hosts/s1'), findsOneWidget);
        });

        testWidgets('no strip when no saved host is online', (t) async {
          await pump(
            t,
            DiscoveryStateLoaded(Page(items: [host('a')])),
            favourites: FavouriteHostsLoaded([
              saved('s2', availability: 'offline'),
            ]),
          );
          expect(find.text('Saved hosts online'), findsNothing);
        });

        testWidgets('C01 header, chips and grid', (t) async {
          final g = await pump(
            t,
            DiscoveryStateLoaded(
              Page(
                items: [
                  host('a'),
                  host('b', availability: 'busy'),
                ],
              ),
            ),
          );
          expect(find.text('Good evening, Arjun'), findsOneWidget);
          expect(find.text('12,480'), findsOneWidget);
          expect(
            find.textContaining('128', findRichText: true),
            findsOneWidget,
          );
          expect(find.text('Host a, 24'), findsOneWidget);
          expect(find.text('In a call'), findsOneWidget);
          await t.tap(find.text('Hindi'));
          verify(() => g.setLanguage('hi')).called(1);
          await t.tap(find.text('Host a, 24'), warnIfMissed: false);
          await t.pump();
          await t.pump(const Duration(milliseconds: 500));
          expect(find.text('route:/hosts/a'), findsOneWidget);
        });

        testWidgets('grid columns adapt to the width', (t) async {
          await pump(
            t,
            DiscoveryStateLoaded(
              Page(items: [for (var i = 0; i < 6; i++) host('$i')]),
            ),
          );
          final grid = t.widget<SliverGrid>(find.byType(SliverGrid));
          final cols =
              (grid.gridDelegate as SliverGridDelegateWithFixedCrossAxisCount)
                  .crossAxisCount;
          expect(cols, size.width < 600 ? 2 : greaterThanOrEqualTo(3));
        });

        testWidgets('balance pill opens Buy Diamonds', (t) async {
          await pump(t, const DiscoveryStateLoaded(Page(items: [])));
          await t.tap(find.text('12,480'));
          await t.pump();
          await t.pump(const Duration(milliseconds: 500));
          expect(find.text('route:/wallet/buy'), findsOneWidget);
        });

        testWidgets('C04 no hosts', (t) async {
          await pump(t, const DiscoveryStateLoaded(Page(items: [])));
          await t.scrollUntilVisible(
            find.text("It's quiet right now"),
            200,
            scrollable: _vertical,
          );
          expect(find.text("It's quiet right now"), findsOneWidget);
        });

        testWidgets('C05 no filter results', (t) async {
          final g = await pump(
            t,
            const DiscoveryStateLoaded(
              Page(items: []),
              DiscoveryFilter(language: 'pa'),
            ),
          );
          await t.scrollUntilVisible(
            find.text('Clear all filters'),
            200,
            scrollable: _vertical,
          );
          await t.drag(_vertical, const Offset(0, -200));
          await t.pump();
          await t.tap(find.text('Clear all filters'));
          verify(g.clearFilters).called(1);
        });

        testWidgets('C06 skeleton', (t) async {
          await pump(t, const DiscoveryStateLoading());
          expect(find.byType(HostCardSkeleton), findsWidgets);
        });

        testWidgets('error offers retry', (t) async {
          final g = await pump(t, const DiscoveryStateFailed(NetworkFailure()));
          await t.scrollUntilVisible(
            find.text('Try again'),
            200,
            scrollable: _vertical,
          );
          expect(find.text("Couldn't load hosts"), findsOneWidget);
          // The 48-pt sort target (Phase 9) made the header taller: bring
          // the button fully on screen (scrollUntilVisible stops at its edge).
          await t.ensureVisible(find.text('Try again'));
          await t.pumpAndSettle();
          await t.tap(find.text('Try again'));
          verify(g.load).called(1);
        });
      });

      group('DiscoveryFiltersPage', () {
        testWidgets('C03 selects and returns a filter', (t) async {
          await pumpPage(
            t,
            const DiscoveryFiltersPage(
              initial: DiscoveryFilter(language: 'hi'),
            ),
            size: size,
          );
          expect(find.text('Filters'), findsOneWidget);
          await t.tap(find.text('Tamil'));
          await t.pump();
          final tamil = t.widget<ChoiceChip>(
            find.widgetWithText(ChoiceChip, 'Tamil'),
          );
          expect(tamil.selected, isTrue);
          await t.scrollUntilVisible(
            find.text('Rate: low to high'),
            200,
            scrollable: _vertical,
          );
          await t.tap(find.text('Rate: low to high'));
          await t.pump();
          expect(find.byIcon(Icons.check_rounded), findsOneWidget);
          await t.tap(find.text('Reset'));
          await t.pump();
          expect(
            t
                .widget<ChoiceChip>(find.widgetWithText(ChoiceChip, 'Any'))
                .selected,
            isTrue,
          );
        });
      });

      group('HostProfilePage', () {
        Future<_Profile> pump(WidgetTester t, HostProfileState s) async {
          final c = _Profile();
          when(() => c.state).thenReturn(s);
          when(() => c.load(any())).thenAnswer((_) async {});
          when(c.toggleFavourite).thenAnswer((_) async {});
          await pumpPage(
            t,
            BlocProvider<HostProfileCubit>.value(
              value: c,
              child: const HostProfilePage(userId: 'a'),
            ),
            size: size,
          );
          return c;
        }

        HostProfileLoaded loaded(String availability) => HostProfileLoaded((
          profile: HostProfile(
            card: host('a', availability: availability),
            bio: 'Chai over coffee',
          ),
          balance: 12480,
          approxPaisePerDiamondMilli: 2200,
        ));

        testWidgets('C07 meets tap-target and label guidelines', (t) async {
          final handle = t.ensureSemantics();
          await pump(t, loaded('available'));
          await expectLater(t, meetsGuideline(androidTapTargetGuideline));
          await expectLater(t, meetsGuideline(labeledTapTargetGuideline));
          handle.dispose();
        });

        testWidgets('C07 shows name, age and a gender symbol', (t) async {
          await pump(
            t,
            const HostProfileLoaded((
              profile: HostProfile(
                card: HostCard(
                  userId: 'a',
                  displayName: 'Host a',
                  photoUrl: null,
                  languages: ['hi'],
                  level: 3,
                  ratePerMinute: 2400,
                  availability: 'available',
                  age: 27,
                  gender: 'woman',
                ),
              ),
              balance: 12480,
              approxPaisePerDiamondMilli: 2200,
            )),
          );
          expect(find.text('Host a, 27'), findsOneWidget);
          expect(find.byIcon(Icons.female_rounded), findsOneWidget);
          expect(find.textContaining('Woman'), findsNothing);
          expect(find.bySemanticsLabel('Woman'), findsOneWidget);
        });

        testWidgets('C07 online: call goes to pre-call', (t) async {
          await pump(t, loaded('available'));
          expect(find.text('Online now'), findsOneWidget);
          // No rupee estimate on the profile (founder, 12 Dec).
          expect(find.textContaining('₹'), findsNothing);
          expect(
            find.textContaining('about 5 min of talk time'),
            findsOneWidget,
          );
          // Phase 9: the button carries the server rate.
          expect(find.text('Video call · 2,400 / min'), findsOneWidget);
          await t.tap(find.textContaining('Video call'));
          await t.pump();
          await t.pump(const Duration(milliseconds: 500));
          expect(find.text('route:/hosts/a/call'), findsOneWidget);
        });

        testWidgets('C08 busy disables calling', (t) async {
          await pump(t, loaded('busy'));
          expect(find.text('In a call. Try again soon'), findsOneWidget);
        });

        testWidgets('C09 offline', (t) async {
          await pump(t, loaded('offline'));
          expect(find.text('Not available right now'), findsOneWidget);
          expect(find.text('Offline'), findsOneWidget);
        });

        testWidgets('message opens a new conversation', (t) async {
          await pump(t, loaded('available'));
          await t.tap(find.byTooltip('Message'));
          await t.pump();
          await t.pump(const Duration(milliseconds: 500));
          expect(find.text('route:/messages/new?peerUserId=a'), findsOneWidget);
        });

        testWidgets('C12 actions: block uses the report route', (t) async {
          await pump(t, loaded('available'));
          await t.tap(find.byTooltip('More actions'));
          await t.pump();
          await t.pump(const Duration(milliseconds: 500));
          expect(find.text('Report Host a'), findsOneWidget);
          await t.tap(find.text('Block Host a'));
          await t.pump();
          await t.pump(const Duration(milliseconds: 500));
          expect(
            find.text('route:/report?userId=a&name=Host+a&mode=block'),
            findsOneWidget,
          );
        });

        testWidgets('the heart saves the host', (t) async {
          final c = await pump(t, loaded('offline'));
          await t.tap(find.byTooltip('Save Host a'));
          verify(c.toggleFavourite).called(1);
        });

        testWidgets('a saved host shows a filled heart', (t) async {
          await pump(t, loaded('offline').withFavourite(true));
          expect(find.byTooltip('Remove from saved hosts'), findsOneWidget);
          expect(find.byIcon(Icons.favorite_rounded), findsOneWidget);
        });

        testWidgets('error', (t) async {
          await pump(t, const HostProfileFailed(NotFoundFailure()));
          expect(
            find.text('This profile is no longer available.'),
            findsOneWidget,
          );
          expect(find.text('Profile not available'), findsOneWidget);
          expect(find.text('Try again'), findsNothing);
        });

        testWidgets('a network error can be retried', (t) async {
          await pump(t, const HostProfileFailed(NetworkFailure()));
          expect(find.text("Couldn't load this profile"), findsOneWidget);
          expect(find.text('Try again'), findsOneWidget);
        });
      });

      group('FavouriteHostsPage', () {
        Future<_Saved> pump(WidgetTester t, FavouriteHostsState s) async {
          final c = _Saved();
          when(() => c.state).thenReturn(s);
          when(
            () => c.load(quiet: any(named: 'quiet')),
          ).thenAnswer((_) async {});
          when(
            () => c.setNotify(any(), notify: any(named: 'notify')),
          ).thenAnswer((_) async {});
          when(() => c.remove(any())).thenAnswer((_) async {});
          await pumpPage(
            t,
            BlocProvider<FavouriteHostsCubit>.value(
              value: c,
              child: const FavouriteHostsPage(),
            ),
            size: size,
          );
          return c;
        }

        testWidgets('meets tap-target and label guidelines', (t) async {
          final handle = t.ensureSemantics();
          await pump(t, FavouriteHostsLoaded([saved('a'), saved('b')]));
          await expectLater(t, meetsGuideline(androidTapTargetGuideline));
          await expectLater(t, meetsGuideline(labeledTapTargetGuideline));
          handle.dispose();
        });

        testWidgets('lists saved hosts; bell, heart and row work', (t) async {
          final c = await pump(
            t,
            FavouriteHostsLoaded([
              saved('a'),
              saved('b', availability: 'offline'),
            ]),
          );
          expect(find.text('Host a'), findsOneWidget);
          expect(find.text('Host b'), findsOneWidget);
          await t.tap(find.byTooltip('Stop alerts for Host a'));
          verify(() => c.setNotify('a', notify: false)).called(1);
          await t.tap(find.byTooltip('Remove Host b'));
          verify(() => c.remove('b')).called(1);
          await t.tap(find.text('Host a'));
          await t.pump();
          await t.pump(const Duration(milliseconds: 500));
          expect(find.text('route:/hosts/a'), findsOneWidget);
        });

        testWidgets('empty', (t) async {
          await pump(t, const FavouriteHostsLoaded([]));
          expect(find.textContaining('No saved hosts'), findsOneWidget);
        });

        testWidgets('error can be retried', (t) async {
          final c = await pump(t, const FavouriteHostsFailed(NetworkFailure()));
          await t.tap(find.text('Try again'));
          verify(() => c.load()).called(1);
        });
      });
    });
  }
}

final _vertical = find
    .byWidgetPredicate(
      (w) => w is Scrollable && w.axisDirection == AxisDirection.down,
    )
    .first;
