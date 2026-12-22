package jadlog

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/falsos"
)

// Falso é uma Jadlog de mentira, em memória, para os testes Go e o E2E: fala o mesmo HTTP do simulador de frete real (POST
// /embarcador/api/frete/valor, token puro em Authorization, de 1 a 3 itens por chamada, erro por item e erro da chamada) com preços
// determinísticos. Nunca é montado em produção (a configuração recusa NITROUS_JADLOG_FALSO lá). Nada aqui fala com a rede externa.
//
// Preço por remessa: .Package (3) = 12,00 + 2,50 por kg; Expresso (0) = 25,00 + 5,00; Rodoviário (4) = 15,00 + 1,80; Econômico (5) =
// 14,00 + 2,00; .Com (9) = 22,00 + 4,50; outra modalidade de 1 ou 2 números = 18,00 + 3,00 se for de 1 a 14; fora disso «não contratada».
// CEP de destino que começa com «99» não é atendido (erro do item). Conta de 6 números e contrato de 3 números; contrato diferente
// de «123» é inválido (erro da chamada); a modalidade 13 derruba a chamada inteira (erro da chamada). Prazo: .Package 5 dias, Expresso 2, Rodoviário 6, Econômico 7, .Com 3, outras 4.
type Falso struct {
	mu     sync.Mutex
	Token  string // padrão e2e-jadlog-token
	CNPJ   string // padrão 11222333000181
	Falha  int    // se > 0, a cotação responde com este status (indisponibilidade)
	Atraso time.Duration

	Chamadas int
	// Ultimo guarda o corpo do último pedido (o teste confere o que o Nitrous mandou) e a Authorization recebida.
	Ultimo       map[string]any
	UltimaAuth   string
	ItensPorCall []int
}

func NovoFalso() *Falso {
	f := &Falso{Token: "e2e-jadlog-token", CNPJ: "11222333000181"}
	f.Reiniciar()
	return f
}

// Reiniciar limpa o estado (o acesso aceito fica).
func (f *Falso) Reiniciar() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Chamadas, f.Ultimo, f.UltimaAuth, f.ItensPorCall = 0, nil, "", nil
	f.Falha, f.Atraso = 0, 0
}

func (f *Falso) Contagem() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Chamadas
}

// DefinirFalha faz a cotação responder com este status (0 desliga); seguro para uso concorrente.
func (f *Falso) DefinirFalha(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Falha = status
}

// DefinirAtraso faz a cotação demorar (0 desliga); seguro para uso concorrente.
func (f *Falso) DefinirAtraso(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Atraso = d
}

var tabela = map[int][3]float64{ // base, por kg, prazo
	3: {12, 2.5, 5}, 0: {25, 5, 2}, 4: {15, 1.8, 6}, 5: {14, 2, 7}, 9: {22, 4.5, 3},
}

// ServeHTTP atende o falso; o caminho já vem sem o prefixo de montagem (use http.StripPrefix).
func (f *Falso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	atraso := f.Atraso
	f.mu.Unlock()
	if r.URL.Path != rotaFrete || r.Method != http.MethodPost {
		falsos.JSON(w, http.StatusNotFound, map[string]any{"error": map[string]any{"id": -1, "descricao": "não encontrado"}})
		return
	}
	if atraso > 0 {
		if espera.Dormir(r.Context(), atraso) != nil {
			return
		}
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<18))
	var in struct {
		Frete []map[string]any `json:"frete"`
	}
	f.mu.Lock()
	f.Chamadas++
	f.UltimaAuth = r.Header.Get("Authorization")
	_ = json.Unmarshal(raw, &f.Ultimo)
	falha, ok := f.Falha, f.UltimaAuth == f.Token
	f.mu.Unlock()
	if falha > 0 {
		falsos.JSON(w, falha, map[string]any{"error": map[string]any{"id": -1, "descricao": "indisponível"}})
		return
	}
	if !ok {
		falsos.JSON(w, http.StatusUnauthorized, map[string]any{"error": map[string]any{"id": -1, "descricao": "Token inválido"}})
		return
	}
	if json.Unmarshal(raw, &in) != nil || len(in.Frete) == 0 || len(in.Frete) > 3 {
		falsos.JSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"id": -1, "descricao": "frete deve ter de 1 a 3 itens"}})
		return
	}
	f.mu.Lock()
	f.ItensPorCall = append(f.ItensPorCall, len(in.Frete))
	f.mu.Unlock()
	for i, it := range in.Frete {
		if c, _ := it["contrato"].(string); c != "" && c != "123" {
			falsos.JSON(w, http.StatusOK, map[string]any{"frete": in.Frete, "error": map[string]any{"id": -1, "descricao": "frete[" + string(rune('0'+i)) + "].contrato Numero de contrato invalido"}})
			return
		}
		if c, _ := it["cnpj"].(string); c != f.CNPJ {
			falsos.JSON(w, http.StatusOK, map[string]any{"frete": in.Frete, "error": map[string]any{"id": -1, "descricao": "frete[" + string(rune('0'+i)) + "].cnpj nao encontrado"}})
			return
		}
	}
	for _, it := range in.Frete {
		if m, _ := it["modalidade"].(float64); int(m) == 13 { // modalidade que derruba a chamada inteira (testa o resultado parcial)
			falsos.JSON(w, http.StatusOK, map[string]any{"frete": in.Frete, "error": map[string]any{"id": -1, "descricao": "modalidade 13 não disponível para este contrato"}})
			return
		}
	}
	out := make([]map[string]any, 0, len(in.Frete))
	for _, it := range in.Frete {
		peso, _ := it["peso"].(float64)
		mod, _ := it["modalidade"].(float64)
		cepDes, _ := it["cepdes"].(string)
		item := map[string]any{"cepori": it["cepori"], "cepdes": cepDes, "modalidade": int(mod), "peso": peso, "cnpj": it["cnpj"], "tpentrega": it["tpentrega"], "tpseguro": it["tpseguro"], "vldeclarado": it["vldeclarado"]}
		t, conhecida := tabela[int(mod)]
		switch {
		case peso <= 0 || len(cepDes) != 8:
			item["erro"] = map[string]any{"id": -2, "descricao": "Parâmetros inválidos."}
		case strings.HasPrefix(cepDes, "99"):
			item["erro"] = map[string]any{"id": -3, "descricao": "CEP de destino não atendido."}
		case !conhecida && (mod < 1 || mod > 14):
			item["erro"] = map[string]any{"id": -4, "descricao": "Modalidade não contratada."}
		default:
			if !conhecida {
				t = [3]float64{18, 3, 4}
			}
			item["vltotal"] = float64(int((t[0]+t[1]*peso)*100+0.5)) / 100
			item["prazo"] = int(t[2])
		}
		out = append(out, item)
	}
	falsos.JSON(w, http.StatusOK, map[string]any{"frete": out})
}
