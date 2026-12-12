//go:build !evals

package rpc

func mapEvalStoreError(_ error) error {
	return nil
}

func appendEvalArrowErrors(badRequest, notFound []error) ([]error, []error) {
	return badRequest, notFound
}
