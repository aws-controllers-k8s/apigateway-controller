	if rqErr := requeueIfMethodNotFound(err); rqErr != nil {
		rm.metrics.RecordAPICall("CREATE", "PutIntegration", err)
		return nil, rqErr
	}
