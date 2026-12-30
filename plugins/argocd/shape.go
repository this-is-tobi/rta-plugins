package main

import (
	"maps"
	"strings"
)

// shape is what of a manifest of Argo CD's own holds no secret, as the tree of
// its keys: nil where the value may be shown, and what is known of the keys below
// where there are some. A list is of the shape of its elements, and anyKey stands
// for the keys nobody can list.
//
// It says what is harmless, and never what is a secret: a field Argo CD adds, and
// one forgotten here, is then hidden rather than shown. What people put a password
// in is left out by intention: a parameter's value, the Helm values in both their
// writings, a patch, a plugin's or a jsonnet's variable, a label or an annotation
// for every resource, and the manifests and the info of an operation.
type shape map[string]shape

const anyKey = "*"

// lastApplied is the annotation kubectl, and Argo CD with it, keeps the whole of a
// manifest in.
const lastApplied = "kubectl.kubernetes.io/last-applied-configuration"

// at is what is known of what is under key, false when nothing is.
func (s shape) at(key string) (shape, bool) {
	below, ok := s[key]
	if !ok {
		below, ok = s[anyKey]
	}
	return below, ok
}

// keys is a shape of the keys named, whose values may be shown, and of those with
// more below them.
func keys(shown string, more shape) shape {
	out := maps.Clone(more)
	if out == nil {
		out = shape{}
	}
	for _, key := range strings.Fields(shown) {
		out[key] = nil
	}
	return out
}

var (
	labels = shape{anyKey: nil}

	metadata = keys("name generateName namespace uid resourceVersion generation creationTimestamp deletionTimestamp "+
		"deletionGracePeriodSeconds finalizers", shape{
		"labels": labels,
		// The ones Argo CD itself acts on. kubectl and others keep a whole manifest in
		// one of theirs.
		"annotations": keys("argocd.argoproj.io/compare-options argocd.argoproj.io/hook argocd.argoproj.io/hook-delete-policy "+
			"argocd.argoproj.io/manifest-generate-paths argocd.argoproj.io/refresh argocd.argoproj.io/sync-options "+
			"argocd.argoproj.io/sync-wave argocd.argoproj.io/tracking-id", nil),
		"ownerReferences": keys("apiVersion kind name uid controller blockOwnerDeletion", nil),
		"managedFields":   keys("apiVersion fieldsType manager operation subresource time", nil),
	})

	resource    = keys("group kind namespace name version", nil)
	destinedFor = keys("name namespace server", nil)
	variable    = keys("name", nil)

	renderedFrom = keys("repoURL path chart ref name targetRevision tagPrefix", shape{
		"helm": keys("releaseName namespace version valueFiles ignoreMissingValueFiles passCredentials skipCrds skipTests "+
			"skipSchemaValidation kubeVersion apiVersions", shape{
			"parameters":     keys("name forceString", nil),
			"fileParameters": keys("name path", nil),
		}),
		"kustomize": keys("version namespace namePrefix nameSuffix images components ignoreMissingComponents forceCommonLabels "+
			"forceCommonAnnotations commonAnnotationsEnvsubst labelWithoutSelector labelIncludeTemplates kubeVersion apiVersions", shape{
			"replicas": keys("name count", nil),
			"patches":  keys("path", shape{"target": resource}),
		}),
		"directory": keys("recurse include exclude disableExtensionFilter", shape{
			"jsonnet": keys("libs", shape{"extVars": keys("name code", nil), "tlas": keys("name code", nil)}),
		}),
		"plugin": keys("name", shape{"env": variable, "parameters": variable}),
	})

	hydrated = shape{"drySource": renderedFrom, "syncSource": keys("repoURL path targetBranch", nil), "hydrateTo": keys("targetBranch", nil)}

	retried = keys("limit refresh", shape{"backoff": keys("duration factor maxDuration", nil)})

	ignored = keys("group kind namespace name jsonPointers managedFieldsManagers", nil)

	applicationSpec = keys("project revisionHistoryLimit", shape{
		"source":            renderedFrom,
		"sources":           renderedFrom,
		"sourceHydrator":    hydrated,
		"destination":       destinedFor,
		"info":              variable,
		"ignoreDifferences": ignored,
		"syncPolicy": keys("syncOptions", shape{
			"automated":                keys("enabled prune selfHeal allowEmpty", nil),
			"retry":                    retried,
			"managedNamespaceMetadata": {"labels": labels},
		}),
	})

	// The manifest of an application, as git or the cluster has it.
	application = keys("apiVersion kind", shape{"metadata": metadata, "spec": applicationSpec})
)

// answered is an application as Argo CD's API gives it, with what became of it. A
// message is Argo CD's own sentence: it is looked through for the values and is
// none of them.
var answered = func() shape {
	initiated := keys("automated username", nil)
	operation := shape{
		"info":        variable,
		"initiatedBy": initiated,
		"retry":       retried,
		"sync": keys("autoHealAttemptsCount selfHealAttemptsCount dryRun prune revision revisions syncOptions", shape{
			"resources":    resource,
			"source":       renderedFrom,
			"sources":      renderedFrom,
			"syncStrategy": {"apply": keys("force", nil), "hook": keys("force", nil)},
		}),
	}
	health := keys("status message lastTransitionTime", nil)
	hydration := keys("drySHA hydratedSHA message phase startedAt finishedAt", shape{"sourceHydrator": hydrated})
	out := maps.Clone(application)
	// kubectl keeps what it applied in an annotation, as JSON: an application once
	// more, whose path and project are no more to be missed in a sentence there.
	notes := maps.Clone(metadata["annotations"])
	notes[lastApplied] = application
	out["metadata"] = maps.Clone(metadata)
	out["metadata"]["annotations"] = notes
	out["operation"] = operation
	out["status"] = keys("controllerNamespace observedAt reconciledAt resourceHealthSource sourceType sourceTypes", shape{
		"conditions": keys("type message lastTransitionTime", nil),
		"health":     health,
		"history": keys("id revision revisions deployedAt deployStartedAt", shape{
			"initiatedBy": initiated, "source": renderedFrom, "sources": renderedFrom}),
		"operationState": keys("phase message startedAt finishedAt retryCount", shape{
			"operation": operation,
			"syncResult": keys("revision revisions", shape{
				"source":  renderedFrom,
				"sources": renderedFrom,
				"resources": keys("group version kind namespace name status message hookType hookPhase syncPhase images",
					nil)}),
		}),
		"resources": keys("group version kind namespace name status hook requiresPruning requiresDeletionConfirmation syncWave",
			shape{"health": health}),
		"sourceHydrator": keys("lastComparedDryRevision", shape{"currentOperation": hydration, "lastSuccessfulOperation": hydration}),
		"summary":        keys("externalURLs images isAppOfApps", nil),
		"sync": keys("status revision revisions", shape{"comparedTo": {
			"destination": destinedFor, "ignoreDifferences": ignored, "source": renderedFrom, "sources": renderedFrom}}),
	})
	return out
}()

// answeredCluster and answeredRepository are a cluster and a repository as the
// API lists them. Argo CD leaves the credentials out of both, which nothing here
// rests on.
var (
	connection = keys("status message attemptedAt", nil)

	answeredCluster = keys("name server project serverVersion namespaces clusterResources shard refreshRequestedAt", shape{
		"connectionState": connection,
		"labels":          labels,
		"info": keys("serverVersion apiVersions applicationsCount", shape{
			"connectionState": connection, "cacheInfo": keys("apisCount resourcesCount lastCacheSyncTime", nil)}),
	})

	answeredRepository = keys("repo name type project insecure insecureIgnoreHostKey enableLfs enableOCI inheritedCreds "+
		"forceHttpBasicAuth insecureOCIForceHttp useAzureWorkloadIdentity depth", shape{"connectionState": connection})
)
