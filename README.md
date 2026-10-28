# pgb-sdk-go

Official Go client SDK for **PGB Hub**.

## Installation

```bash
go get github.com/PGBHub/pgb-sdk-go
```

## Quick Start

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/PGBHub/pgb-sdk-go"
)

func main() {
	// ProjectID alone targets https://my-project.pgbhub.app. The key picks the
	// database; set Database only to name one explicitly.
	client := pgbhub.NewClient(pgbhub.Config{
		APIKey:    "your_api_key",
		ProjectID: "my-project",
	})

	ctx := context.Background()

	// Invoke a declarative action
	res, err := client.InvokeAction(ctx, "approveOrder", map[string]any{
		"orderId": "ord_102",
		"userId":  "usr_99",
	}, false)
	if err != nil {
		log.Fatalf("Action failed: %v", err)
	}

	fmt.Printf("Status: %s (took %.2f ms)\n", res.Status, res.DurationMS)
	fmt.Printf("Results: %s\n", string(res.Results))
}
```

## Configuration

Every field can come from the environment: `PGBHUB_API_KEY` (or `PGBHUB_PUBLISHABLE_KEY`), `PGBHUB_PROJECT_ID`, `PGBHUB_ENDPOINT` / `PGBHUB_PROJECT_URL`, `PGBHUB_PROJECT_DOMAIN` (default `pgbhub.app`), `PGBHUB_DATABASE`.
`Config` also takes `Timeout` (30s), `MaxRetries` (2) and `RetryDelay` (300ms). Reads retry on 502/503/504 and connection errors; writes never retry.

## Errors

Failures are `*pgbhub.APIError` with the server's message, `StatusCode`, `Code`, `RetryAfter` (rate limits) and the raw `Body`:

```go
var apiErr *pgbhub.APIError
if errors.As(err, &apiErr) && apiErr.StatusCode == 429 {
	time.Sleep(apiErr.RetryAfter)
}
```

## Auth

```go
auth := client.Auth

res, _ := auth.SignUpWith(ctx, pgbhub.SignUpParams{Email: "a@example.com", Password: "a-long-password", RedirectTo: "https://app.example.com/welcome"})
if res.VerificationRequired { /* no session yet: the user must click the emailed link */ }

login, _ := auth.SignIn(ctx, "a@example.com", "a-long-password")
if login.MFARequired {
	auth.VerifyMFA(ctx, login.ChallengeToken, "123456")
}

auth.ForgotPassword(ctx, "a@example.com", "https://app.example.com/reset")
auth.ResetPassword(ctx, tokenFromTheLink, "a-new-long-password")
auth.RequestOTP(ctx, email);  auth.VerifyOTP(ctx, email, "123456")
auth.SendMagicLinkTo(ctx, email, redirect); auth.VerifyMagicLink(ctx, token)

auth.ChangePassword(ctx, "old", "new")
auth.UpdateUser(ctx, map[string]any{"plan": "pro"})
auth.Events(ctx); auth.ListSessions(ctx); auth.RevokeOtherSessions(ctx)
auth.DeleteAccount(ctx, "password")

auth.OAuthStart(ctx, "google", "https://app.example.com/callback")
auth.Settings(ctx) // which methods are on, password policy, providers
```

One-time codes and links are only ever emailed; the API never returns them.

## Actions

```go
res, _ := client.Actions.Run(ctx, "saveUser", map[string]any{"email": "a@example.com"}, true) // dry run
fmt.Println(res.EffectsPreview)

client.Actions.Register(ctx, pgbhub.RegisterActionOptions{
	Name: "signup",
	SQL:  "INSERT INTO users (email) VALUES (%(email)s) RETURNING id",
	Effects: []pgbhub.ActionEffect{
		{"type": "mail", "to": "{{params.email}}", "subject": "Welcome", "body": "Hi!"},
		{"type": "queue", "queue": "onboarding", "payload": map[string]any{"user": "{{results.0.id}}"}},
	},
})
client.Actions.List(ctx); client.Actions.Get(ctx, "signup"); client.Actions.Delete(ctx, "signup")
client.Actions.Deliveries(ctx, pgbhub.DeliveryFilter{Status: "failed"}); client.Actions.RetryDelivery(ctx, 12)
```

Effects run after the SQL commits, retry on their own, and can target a function, queue, mail, event, job, realtime channel, container, another action, or a webhook.

## Mail

```go
res, err := client.Mail.Send(ctx, pgbhub.SendMailOptions{
	To:      "alex@example.com",
	Subject: "Your receipt",
	Text:    "Thanks for your order.",
	HTML:    "<p>Thanks for your order.</p>",
	ReplyTo: "support@acme.dev", // optional: one address for the Reply-To header
})
if pgbhub.IsMailProviderUnavailable(err) {
	// 503, Code "MAIL_PROVIDER_UNAVAILABLE": no mail provider configured right now
} else if err != nil {
	log.Fatal(err)
} else {
	fmt.Println(res.MessageID)
}
```

Sending needs the project's **secret key**. `ReplyTo` is a single address: line breaks, commas and semicolons are refused with a 400. `MessageID` identifies the sent message (on an older server it is filled from `MailID`). Sends are never retried.

## Storage: private buckets and signed URLs

Buckets are **public** by default. A **private** bucket's objects are readable only with the project's
**secret** key (`pgb_sec_...`), by project members in the console, or through a signed URL. Publishable keys
(`pgb_pub_...`) never read private objects, and a private object's public URL answers 404 to anyone without
the secret key: hand out a signed URL instead.

These calls need the secret key, so make them on a server:

```go
client := pgbhub.NewClient(pgbhub.Config{ProjectID: "my-project", APIKey: os.Getenv("PGB_SECRET_KEY")})

// Visibility defaults to public.
client.Storage.CreateBucket(ctx, "receipts", &pgbhub.CreateBucketOptions{Visibility: pgbhub.BucketPrivate})

// A 15-minute download link for one object (at most 24 hours for GET).
link, err := client.Storage.CreateSignedURL(ctx, "receipts", "2026/inv-1.pdf", &pgbhub.SignedURLOptions{ExpiresIn: 15 * time.Minute})

// An upload link (at most 1 hour). With ContentType, the upload must use exactly that type.
put, err := client.Storage.CreateSignedURL(ctx, "receipts", "2026/inv-2.pdf",
	&pgbhub.SignedURLOptions{Method: "PUT", ContentType: "application/pdf"})
res, err := client.Storage.UploadToSignedURL(ctx, put.URL, bytes.NewReader(pdf), "application/pdf") // no API key: the URL is the credential

client.Storage.SetBucketVisibility(ctx, "receipts", pgbhub.BucketPrivate, nil)
client.Storage.SetBucketVisibility(ctx, "assets", pgbhub.BucketPublic,
	&pgbhub.SetBucketVisibilityOptions{ConfirmPublic: true}) // ErrConfirmPublicRequired without it
```

- `CreateSignedURL` calls `POST /storage/sign` on the project's address (`ProjectID` or a
  `https://<slug>.pgbhub.app` endpoint). `CreateBucket` and `SetBucketVisibility` address the project by
  `ProjectID`, or by the slug in that endpoint.
- Anyone holding a signed URL can use it until it expires. A GET URL also answers HEAD.
- Without a bound `ContentType`, a signed PUT refuses HTML, SVG, XML and JavaScript (415).
- Making a bucket private takes effect within seconds, but copies a browser or the CDN already fetched are not
  recalled.

## License

MIT © [PGBHub](https://github.com/PGBHub)
