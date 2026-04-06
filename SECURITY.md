# Security Policy

## Supported Versions

| Version | Supported          |
| ------- | ------------------ |
| 3.x.x   | :white_check_mark: |
| < 3.0   | :x:                |

## Reporting a Vulnerability

We take security seriously. If you discover a security vulnerability, please follow these steps:

### Do NOT

- Open a public GitHub issue for security vulnerabilities
- Disclose the vulnerability publicly before it has been addressed
- Exploit the vulnerability beyond what is necessary to demonstrate it

### Do

1. **Email**: Send details to the repository maintainers privately
2. **Include**:
   - Description of the vulnerability
   - Steps to reproduce
   - Potential impact
   - Suggested fix (if any)

### What to Expect

- **Acknowledgment**: Within 48 hours of your report
- **Status Update**: Within 7 days with our assessment
- **Resolution Timeline**: Depends on severity
  - Critical: 24-48 hours
  - High: 7 days
  - Medium: 30 days
  - Low: 90 days

### Scope

The following are in scope for security reports:

- Authentication/Authorization bypasses
- API key exposure or leakage
- Injection vulnerabilities
- Sensitive data exposure
- Cryptographic weaknesses
- Exchange API security issues

### Out of Scope

- Trading strategy effectiveness
- Market-related losses
- Rate limiting issues (unless exploitable)
- Issues in dependencies (report to upstream)

## Security Best Practices

When using this trading system:

1. **API Keys**
   - Never commit `.env` files
   - Use read-only API keys when possible
   - Enable IP whitelisting on exchanges
   - Rotate keys periodically

2. **Deployment**
   - Run services in isolated networks
   - Use Docker secrets for sensitive data
   - Keep dependencies updated
   - Monitor for unusual activity

3. **Configuration**
   - Review default settings before production
   - Set appropriate position size limits
   - Enable all available exchange security features

## Acknowledgments

We appreciate responsible disclosure and will acknowledge security researchers who help improve our security (with permission).
