# Perfeng enrollment

Perfeng is the first enrolled project for registry qualification. This record defines the agreed access model. Actual grants and qualification results are tracked in [Infrastructure #226](https://github.com/stanimirivanov/k8s-infrastructure/issues/226).

| Responsibility | Owner |
| --- | --- |
| Build candidates, publish candidate manifests, maintain the installer and its read-only acquisition workflow | stanimirivanov/perfeng-deploy |
| Verify candidate inputs, promote to retained packages and report the final digest references | Operations through stanimirivanov/registry-operations |
| Approve a release after verifying the independent recovery copy | Operations through the separate private approval repository |
| Qualify registry access, isolation, retention and restore | stanimirivanov/k8s-infrastructure |

## Qualification packages

All paths below are under `ghcr.io/stanimirivanov/`. The intended visibility is private.

| Scope | Argo package | Release and provenance package |
| --- | --- | --- |
| Perfeng candidates (tenant A) | `registry-qualification-a/argo` | `registry-qualification-a/releases` |
| Perfeng retained (tenant A) | `registry-qualification-a-retained/argo` | `registry-qualification-a-retained/releases` |
| Tenant B isolation controls | `registry-qualification-b/argo` | `registry-qualification-b/releases` |

## Agreed effective grants

| Principal | A candidate Argo | A candidate releases | A retained Argo | A retained releases | Both B packages |
| --- | --- | --- | --- | --- | --- |
| perfeng-deploy candidate publisher | Write | Write | Read | Read | Deny |
| registry-operations promotion job | Read | Read | Write | Write | Deny |
| perfeng-deploy installer acquisition job | Read | Read | Read | Read | Deny |
| Argo repo-server machine account | Deny | Deny | Read | Deny | Deny |
| k8s-infrastructure tenant B publisher | Deny | Deny | Deny | Deny | Write |
| Anonymous | Deny | Deny | Deny | Deny | Deny |

Write includes pull. The two Deploy jobs share repository-level grants; the acquisition job restricts its token to package reads. For approved installations its allowlist must select the retained pair. The approved descriptor must bind the final retained destinations. Only Operations has workflow write access to Perfeng retained packages. Tenant B has no enrollment here; its packages exist in this matrix solely to test isolation.

Use explicit package grants and check their effective roles after bootstrap. The first retention test pairs a successful candidate write with three independent attempts by the ordinary publisher on each retained package: new tag creation, tag replacement and version deletion. Verify each denial and original content through an independent reader. Production publication stays gated on Infrastructure qualification.
