# Rehearse: a scenario that needs a tool the machine lacks

**Status:** pending
**Verifies:** demo#ac:needs-tool

```bash
command -v lake >/dev/null || { echo "lake is not installed"; exit 127; }
lake --version
```
