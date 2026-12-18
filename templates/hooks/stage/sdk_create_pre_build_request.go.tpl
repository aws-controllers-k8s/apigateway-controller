	if err := validateAccessLogSettings(desired.ko.Spec.AccessLogSettings); err != nil {
		return nil, err
	}
