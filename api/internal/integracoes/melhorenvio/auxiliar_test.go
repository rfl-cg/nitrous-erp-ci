package melhorenvio

import (
	"net/http"

	"nitrous/api/internal/platform/rede"
)

var httpSemRedirecionar = http.Client{CheckRedirect: rede.SemRedirecionar}
