# Security Policy

If you suspect you have found a vulnerability in Apptainer we want
to work with you so that it can be investigated, fixed, and disclosed in
a responsible manner. Please follow the steps in our published
[Security Policy](https://apptainer.org/security-policy/), which begins with
contacting us privately via `security@apptainer.org`.

We disclose vulnerabilities found in Apptainer through public
CVE reports, and notifications on our community channels. We encourage
all users to monitor new releases of Apptainer for security
information. Security patches are applied to the latest open-source
release.

Do not consider attacker-controlled content of container images as a
security risk to an Apptainer user.  That is outside of Apptainer's
threat model.  Apptainer users implicitly trust the content of images
that they run.  On the other hand, privilege escalation based on
container image content is a valid concern.

## LLM / AI Discovery of Security Issues

Like other open source projects, Apptainer increasingly receives reports of
potential security vulnerabilities that have been wholly or mostly generated
using LLMs / AI tooling. While these tools can identify valid security issues,
they can also generate false positives. The ease of generation of (duplicate)
reports raises the burden on maintainers.

To minimise the impact on the project, please:

* Disclose to what extent the findings were LLM generated, and which model(s)
  were used. This information will allow us to improve internal procedures.
* Ensure that the model has followed the guidance in our [AGENTS.md](AGENTS.md)
  file regarding common false positives and required security analysis context.
* Provide context around the reported vulnerability that demonstrates
  understanding of how Apptainer is used, and how it differs from other
  container runtimes, where appropriate.
* Be as concise as possible. Edit excessively detailed LLM output &
  over-complicated reproducer scripts.
* Answer any queries from maintainers yourself, rather than replying with direct
  LLM output.
