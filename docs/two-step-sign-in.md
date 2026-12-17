# Two-step sign-in

Two-step sign-in exists since version @@VERSION@@.

Everything Smokeping-ng can do, from adding checks to sending test messages, depends on the administrator account.
With two-step sign-in, a stolen or guessed password alone no longer opens it: signing in also needs a code from an
authenticator app on your phone or in your password manager. The codes follow the open standard TOTP (RFC 6238), so
any common app works, for example Aegis, 2FAS, Google Authenticator, Microsoft Authenticator or the one built into
1Password, Bitwarden and KeePassXC.

Two-step sign-in is optional and set per account.

## Turning it on

1. Open the account menu at the bottom of the sidebar and choose **Account and two-step sign-in** (or search for it
   with Ctrl K).
2. Choose **Set up authenticator app** and confirm your password.
3. Scan the QR code with the app. If the camera is not at hand, open **Cannot scan? Type the key instead** and type
   the key into the app.
4. Type the first code the app shows and choose **Turn on**. This has to happen within `auth.totp_setup_minutes`;
   afterwards the setup starts again with a new key.
5. Save the recovery codes, for example in your password manager or as the downloaded text file. They are shown only
   this once.

Turning it on signs out every other session of the account, so that afterwards only sign-ins with a code are open.

## Signing in

After the user name and password, the sign-in page asks for the code of the app. **Use a recovery code** takes one of
the recovery codes instead; each of them works once. The account page shows how many are left and creates a new set
with **New recovery codes**, which ends the old ones.

Each code of the app works only once. A code that was already used is refused with a hint to wait for the next one.
If the codes of the app keep failing, the clock of the phone is usually wrong: set it to automatic time.

## Turning it off

**Turn off** on the account page asks for the password and a code of the app or a recovery code. Afterwards the
password alone signs in again.

## Lost the phone and the recovery codes

The operator of the server can turn two-step sign-in off for an account:

```sh
spng totp-reset admin
# in Docker:
docker exec <container> spng totp-reset admin
```

The account then signs in with its password and can set up an app again.

## Protection against guessing

Wrong codes count like wrong passwords: after `auth.max_failed_logins` wrong passwords or codes in a row the account is
locked for `auth.lockout_minutes`, and they count toward `auth.max_failures_per_address` for the address they came
from. A right password without a code neither counts nor clears the count, so it cannot be used to reset the guesses of
a code. The same limits apply when the password and code are confirmed on the account page.

## Where the key is kept

The key of the app is stored sealed with the key file `security.key_file`, like the addresses of notification
channels. Keep the key file in the backup together with the database. A database restored without its key file cannot
read the keys; then reset two-step sign-in with `spng totp-reset`. Only a SHA-256 of each recovery code is stored.

## Settings

| Setting | Default | Meaning |
| --- | --- | --- |
| `auth.totp_issuer` | `Smokeping-ng` | Name the app shows above the codes. Give each server its own name. |
| `auth.totp_algorithm` | `SHA1` | Hash of the codes: `SHA1`, `SHA256` or `SHA512`. Many apps only know `SHA1`. |
| `auth.totp_digits` | `6` | Digits per code, 6 to 8. Many apps only know 6. |
| `auth.totp_period_seconds` | `30` | Seconds a code stays the same, 15 to 120. Many apps only know 30. |
| `auth.totp_drift_steps` | `1` | Earlier and later codes that count as well, for clocks that run a little off. `0` accepts only the current code. |
| `auth.totp_setup_minutes` | `10` | Minutes to confirm a new app with its first code. |
| `auth.totp_recovery_codes` | `10` | Recovery codes per account, 1 to 50. |

Issuer, algorithm, digits and period apply to apps set up afterwards. An app that is already set up keeps the values it
was set up with.

## API

All calls except the sign-in need a session.

| Call | Body | Answer |
| --- | --- | --- |
| `POST /api/v1/session` | `username`, `password`, `code` | The session cookie. Without `code`, an account with two-step sign-in answers `401` with the error code `totp_required`. `code` takes a code of the app or a recovery code. |
| `GET /api/v1/account/totp` | | `totp`: `enabled`, `algorithm`, `digits`, `period`, `recoveryCodesLeft` |
| `POST /api/v1/account/totp/setup` | `password` | `setup`: `secret`, `uri` (otpauth address), `qr` (SVG as data URL), `algorithm`, `digits`, `period`, `expiresAt` |
| `POST /api/v1/account/totp/enable` | `code` (first code of the app) | `recoveryCodes` |
| `POST /api/v1/account/totp/recovery-codes` | `password`, `code` | `recoveryCodes`, which replace the old ones |
| `POST /api/v1/account/totp/disable` | `password`, `code` | `204` |

Error codes: `invalid_totp` (wrong code), `totp_used` (code already used), `wrong_password`, `totp_already_on`,
`totp_off`, `totp_no_setup`, `totp_setup_expired`, `totp_unavailable` (no key file loaded), `account_locked` and
`too_many_attempts`. Each error carries a `message` and a `hint` with the next step.
