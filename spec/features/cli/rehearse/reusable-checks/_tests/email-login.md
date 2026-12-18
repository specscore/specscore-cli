---
format: https://specscore.org/scenario-specification
---

# Rehearse: Email sign-in hardens the session and lands on the dashboard

**Status:** pending
**Verifies:** cli/rehearse/reusable-checks#ac:use-reused-across-scenarios

## Given a registered user with an email and password
```bash
echo 'email=ada@example.com' > form.txt
echo 'password=s3cr3t' >> form.txt
```

## When the email form is POSTed to the sign-in endpoint
```bash
# Simulate the server response to a successful form POST.
printf 'HTTP/1.1 302 Found\r\nLocation: /dashboard\r\nSet-Cookie: session=abc; HttpOnly; Secure\r\n\r\n' > out.txt
```

## Then the session is hardened
**Use:** [session-hardened](./_checks/session-hardened.check.md) with response_file=out.txt

## Then the user is redirected to the dashboard
**Use:** [redirected-to-dashboard](./_checks/redirected-to-dashboard.check.md) with response_file=out.txt location=/dashboard

---
*This document follows the https://specscore.org/scenario-specification*
