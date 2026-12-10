# Changelog

## 1.1.0

- Mail: `Text` is optional when `HTML` is set (the platform accepts either); `Status` is `"sent"` or `"queued"`.
- Storage: private buckets and signed URLs (`CreateSignedURL`, `UploadToSignedURL`, `CreateBucket`, `SetBucketVisibility`); a private bucket's objects need the secret key or a signed URL.

## 0.2.0 (unreleased)

**New**
- Storage: private buckets and signed URLs. `client.Storage.CreateSignedURL(ctx, bucket, path, *SignedURLOptions{Method, ExpiresIn, ContentType})` mints a GET or PUT URL for one object (`POST /storage/sign`, secret key). `UploadToSignedURL(ctx, url, body, contentType)` uploads to a signed PUT URL without an API key. `CreateBucket(ctx, name, *CreateBucketOptions{Visibility})` creates a public (default) or private bucket. `SetBucketVisibility(ctx, name, visibility, *SetBucketVisibilityOptions{ConfirmPublic})` changes it; going public returns `ErrConfirmPublicRequired` unless `ConfirmPublic` is set.
- Types: `BucketVisibility` (`BucketPublic`, `BucketPrivate`), `SignedURL`, `SignedUploadResult`, `Bucket`, `BucketVisibilityChange`.
- README: a private bucket's objects need the secret key or a signed URL; their public URLs answer 404.

## 0.1.0 (unreleased)

First release; not yet published.

- Mail: `client.Mail.Send(ctx, pgbhub.SendMailOptions{...})` posts to `/mail/send`. `ReplyTo` is sent as `reply_to`, only when set. `MailSendResult.MessageID` is filled from `MailID` when an older server returns only that.
- Mail: a failed send is an `*APIError` with `StatusCode` and `Code`; with no mail provider configured that is 503 and `ErrCodeMailProviderUnavailable` (`"MAIL_PROVIDER_UNAVAILABLE"`). `pgbhub.IsMailProviderUnavailable(err)` checks for it. Sends are never retried.

**Fixes**
- `ProjectID` alone now targets `https://<project>.pgbhub.app`; docs pointed at `console.pgbhub.com`. Override with `PGBHUB_PROJECT_DOMAIN`.
- A database name is only sent when you configure one (project keys cannot use the default `postgres`).
- `InvokeAction` and `GetSchema` return `*APIError` like every other call, with the server's message instead of a raw body.
- Default request timeout is 30s (was 15s).
- `OTPRequestResult.OTP` and `MagicLinkRequestResult.Token` are removed: the platform never returns them, they are only emailed.
- `GetUser` returns nil only for a signed-out or expired session; other failures are errors.

**New**
- `APIError` gains `Code`, `RetryAfter`, `Body`.
- `Config.Timeout`, `MaxRetries`, `RetryDelay`; reads retry transient failures, writes never do.
- Auth: `Settings`, `SignUpWith`, `SendMagicLinkTo`, `ResendVerification`, `ForgotPassword`, `ResetPassword`, `ChangePassword`, `UpdateUser`, `DeleteAccount`, `Events`, `ListSessions`, `RevokeSession`, `RevokeOtherSessions`, `EnrollMFA`, `ConfirmMFA`, `DisableMFA`, `VerifyMFA`, `OAuthStart`, `OAuthCallback`.
- `client.Actions`: `Run`, `List`, `Get`, `Register` (with effects), `Delete`, `Deliveries`, `RetryDelivery`; `EffectsQueued` / `EffectsPreview` on responses.
