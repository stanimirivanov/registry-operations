# Registry Operations

Operations promotes verified OCI candidates into retained packages for enrolled projects. Start with the project's enrollment to find its owners, package names and intended access.

| Enrolled project | Candidate publisher and installer | Retained-package promotion |
| --- | --- | --- |
| [Perfeng](projects/perfeng/README.md) | stanimirivanov/perfeng-deploy | stanimirivanov/registry-operations |

## Ownership

Operations maintains shared promotion procedures here and reviews changes to each enrollment. Each project owns its candidate build, its installer and its deployment code in its own repository. The registry provider owns service qualification and recovery evidence. Operations signs release approvals through its separately controlled approval process after verification of the retained release and recovery copy.

For a new enrollment, add `projects/<project>/README.md` and a row above in the same PR. Identify the project owner, candidate publisher, retained packages, readers, approval authority and provider qualification record. Review access separately before provisioning it. A directory documents ownership; GitHub grants package access to the repository identity. Every project that grants this repository Write must trust the shared Operations workflows across its retained packages. Projects requiring stronger isolation need separate promotion identities.

Keep signing keys, cluster credentials and private handoff material in their approved custody.

The [offline Go example](internal/promotion/README.md) shows how Operations can recover the four private Perfeng references by request ID. It uses synthetic custody and grants no promotion or installation authority.
