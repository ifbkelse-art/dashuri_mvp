/// Supplies the bearer token for API calls. Implemented by the Supabase
/// adapter; kept as an interface so the network layer has no Supabase import.
abstract interface class AccessTokenProvider {
  Future<String?> accessToken();
}

/// An [AccessTokenProvider] that can force a new token. When the API rejects
/// a token the device still thinks is valid (its clock is behind the
/// server's), [ApiClient] refreshes once and retries the request once.
abstract interface class RefreshableAccessTokenProvider
    implements AccessTokenProvider {
  /// A newly issued token, or null when there is no session.
  Future<String?> refreshedAccessToken();
}
