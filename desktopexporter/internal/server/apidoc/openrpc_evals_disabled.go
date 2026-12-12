//go:build !evals

package apidoc

func registerEvalRPCSchemas(_ map[string]any) {}

func evalRPCSpecs() []rpcMethodSpec {
	return nil
}

func evalRPCParamDescriptor(_ rpcMethodSpec, _ string) (map[string]any, string, bool) {
	return nil, "", false
}

func appendEvalRPCErrors(_ rpcMethodSpec, _ []string, methodErrors []map[string]any) []map[string]any {
	return methodErrors
}

func evalRPCExamples(_ string) []map[string]any {
	return nil
}

func evalStatsDescriptionSuffix() string {
	return ""
}
