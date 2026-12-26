---
status: accepted
date: 2026-12-24
decision-makers: Nathan Zender
---

# Detect G7 security-sensitive logic with ast-grep rules

Amends ADR 0006 (Decision Outcome: G7).

## Context and Problem Statement

ADR 0006 makes security-sensitive logic a mandatory trigger wherever it appears, not only under the security paths: removed auth guards, disabled TLS verification, JWT verification without an algorithm allow list, wildcard CORS with credentials, cookie security flags turned off, hardcoded credentials and new raw SQL construction. ADR 0026 runs content rules through a pinned ast-grep, and ADR 0034 shipped the first pack for G9. How can each G7 pattern be found, including a guard that a change takes away, and how are false positives kept down while `G7.security-content` sends every hit to security at high risk?

## Decision Drivers

- A G7 hit is high risk and pulls in the security reviewers, so each rule must name a concrete unsafe setting or call, not a topic.
- Text in a plain comment or an unrelated string must not fire.
- The first adopters write Go, Python, JavaScript and TypeScript.
- Removed guards are about what a change takes away, which the head's added lines don't show.

## Considered Options

1. Six patterns as ast-grep rules, with removed guards found by scanning the base's copy of removed lines and netting them against the head, and hardcoded credentials left to a secret scanner
2. Removed guards by text: a removed line that mentions auth
3. Path rules only

## Decision Outcome

Chosen option: "Six patterns as ast-grep rules, with removed guards found by scanning the base's copy of removed lines and netting them against the head, and hardcoded credentials left to a secret scanner", because a guard is syntax on both sides, and netting the two sides keeps a moved or edited guard from reading as a removed one.

Hardcoded credentials are not a syntax problem. What marks them is the shape and randomness of the value, in any file type, and a secret scanner such as gitleaks maintains hundreds of those rules. A few token shapes and variable names written as ast-grep rules would find less and flag more harmless literals. Finding them is a separate change that runs gitleaks.

The pack `internal/content/rules/g7.yml` fires `G7.security-content` for Go, Python, JavaScript, TypeScript and TSX:

- **TLS verification off:** Go `InsecureSkipVerify: true`; Python `verify=False`, `ssl._create_unverified_context()`, `check_hostname = False`, `verify_mode = ssl.CERT_NONE`; JS/TS `rejectUnauthorized: false` and `NODE_TLS_REJECT_UNAUTHORIZED = "0"`.
- **JWT without an algorithm allow list:** golang-jwt `jwt.Parse`/`ParseWithClaims` without `jwt.WithValidMethods`; PyJWT `jwt.decode` without `algorithms=`, and `"verify_signature": False`; `jwt.verify` and jose `jwtVerify` without an `algorithms` option.
- **CORS for any origin with credentials:** Go `cors.Options`/`cors.Config` literals that combine credentials with `"*"`, all origins or an origin function, and handlers that set `Access-Control-Allow-Credentials: true` beside a `*` or reflected origin; flask-cors with `supports_credentials=True` and no specific origins, FastAPI's middleware with `allow_origins=["*"]` and credentials, Django's allow-all setting in a module that allows credentials; JS/TS objects with `credentials: true` and `origin: "*"` or `true`.
- **Cookie flags off:** `Secure` or `HttpOnly` false on a Go `http.Cookie`; `secure=False` or `httponly=False` in a cookie call and Django's `*_COOKIE_SECURE`/`*_COOKIE_HTTPONLY = False`; `secure: false` or `httpOnly: false` inside a call named like cookie or session (so a mailer's `secure: false` doesn't fire).
- **SQL built from strings:** a string that starts like a statement (`SELECT ... FROM`, `INSERT INTO`, `UPDATE ... SET`, `DELETE FROM`) joined with `+`, Go `fmt.Sprintf` with a verb, Python f-strings, `%` and `.format`, and JS/TS template literals with substitutions. Parameterised queries don't fire.

- **Removed auth guards** (rules with `metadata.fires_on: removal`): Python decorators such as `@login_required`, `@permission_required`, `@jwt_required` and `@user_passes_test`, and FastAPI `Depends(...)` on a user or token; Express and router calls that pass auth middleware (`requireAuth`, `isAuthenticated`, `passport.authenticate(...)`), NestJS `@UseGuards`, Angular `canActivate`; Go `Use`, `With`, `Group`, route and `Handle` calls that pass auth middleware. The engine runs these rules over the base's copy of each file with removed lines (under the file's head path, so a rename pairs up) and over the head's added lines. Per file and rule, an added match cancels a removed one with the same text, then any left over cancel by count, so a guard that moves or is reworded doesn't fire. Each removed match left fires on its base line, shown as "removed line N". A deleted file is not scanned, since deleting the code a guard protects is not removing the guard.

The JavaScript, TypeScript and TSX rules are one rule written for each grammar, and a test keeps the three copies identical.

### Consequences

- Good, because `G7.security-content` now runs on every change, with file and line evidence for each hit.
- Good, because each rule has positive and negative fixtures in `internal/content/testdata/g7`.
- Bad, because a change that removes a guard from one route and adds the same guard to another in the same file nets to nothing.
- Neutral, because the removal scan is a second ast-grep run per side, only for files with removed lines.
- Bad, because these rules don't find hardcoded credentials, so that part of G7 waits for the secret scanner.
- Bad, because a pattern list can't be complete: other JWT, CORS and SQL libraries go unseen until a rule names them, and some matches will be harmless. Shadow mode (ADR 0013) and calibration on past PRs are how the rules get tuned.

### Confirmation

`internal/content/g7_test.go` scans the fixtures, lists every expected match, checks that every rule has a positive case and that the JavaScript, TypeScript and TSX copies match. `TestG7GuardRemovals` diffs before-and-after fixtures in `testdata/g7-removed` and checks that only the guards taken away fire.
