package book

func WithToiletTrainingSelected(selected bool) AssembleOption {
	return func(o *assembleOptions) { o.toiletTrainingSelected = selected }
}

func WithFoodRefusalSelected(selected bool) AssembleOption {
	return func(o *assembleOptions) { o.foodRefusalSelected = selected }
}
func WithBedWettingSelected(selected bool) AssembleOption {
	return func(o *assembleOptions) { o.bedWettingSelected = selected }
}

func WithRecoverySelected(selected bool) AssembleOption {
	return func(o *assembleOptions) { o.recoverySelected = selected }
}
