	if desired.ko.Spec.AccessLogSettings != nil {
		// CreateStage cannot set access log settings; the update path applies
		// them on the next reconcile.
		ackcondition.SetSynced(&resource{ko}, corev1.ConditionFalse, nil, nil)
	}
