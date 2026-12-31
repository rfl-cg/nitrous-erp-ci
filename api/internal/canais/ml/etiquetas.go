package ml

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/rede"
)

// Etiquetas do Mercado Envios (CV-10). Fatos usados (docs do Mercado Livre «Impressão de etiquetas», a confirmar com uma conta real):
//   - GET /shipments/{id}: status e substatus. A etiqueta só sai com status ready_to_ship e substatus ready_to_print (ou printed);
//     invoice_pending espera a NF-e (EnviarNFe).
//   - GET /shipment_labels?shipment_ids=1,2,3&response_type=pdf|zpl2: até 50 envios por chamada. O PDF já vem com todas as etiquetas;
//     o ZPL vem num ZIP com um arquivo de texto. Erro volta em JSON.
const maxEtiquetasML = 50

// limiteArquivoEtiquetas é o maior arquivo (PDF ou ZIP) aceito do Mercado Livre; acima disso a geração falha em vez de truncar.
const limiteArquivoEtiquetas = 32 << 20

var _ conector.Etiquetador = (*Conector)(nil)

func (c *Conector) MaxEtiquetas() int { return maxEtiquetasML }

type envioEtiquetaML struct {
	Status       string `json:"status"`
	Substatus    string `json:"substatus"`
	LogisticType string `json:"logistic_type"`
}

func (c *Conector) SituacaoEtiqueta(ctx context.Context, cr conector.Credencial, envioID string) (conector.SituacaoEtiqueta, error) {
	envioID = strings.TrimSpace(envioID)
	if envioID == "" {
		return conector.SituacaoEtiqueta{Motivo: "O pedido não tem envio pelo Mercado Envios."}, nil
	}
	var e envioEtiquetaML
	if err := c.get(ctx, cr, "/shipments/"+url.PathEscape(envioID), &e); err != nil {
		if regra, ok := conector.Regra(err); ok && regra.Codigo == "nao_encontrado" {
			return conector.SituacaoEtiqueta{Motivo: "O Mercado Livre não encontrou o envio."}, nil
		}
		return conector.SituacaoEtiqueta{}, err
	}
	st, sub := strings.ToLower(e.Status), strings.ToLower(e.Substatus)
	switch {
	case strings.ToLower(e.LogisticType) == "fulfillment":
		return conector.SituacaoEtiqueta{Motivo: "Envio Full: a etiqueta é gerada pelo Mercado Livre."}, nil
	case st == "cancelled":
		return conector.SituacaoEtiqueta{Motivo: "O envio foi cancelado."}, nil
	case st == "shipped" || st == "delivered" || st == "not_delivered":
		return conector.SituacaoEtiqueta{Motivo: "O envio já foi postado; não há etiqueta para imprimir."}, nil
	case st == "ready_to_ship" && sub == "invoice_pending":
		return conector.SituacaoEtiqueta{Motivo: "O Mercado Livre aguarda a NF-e do pedido; envie a nota ao canal e tente novamente."}, nil
	case st == "ready_to_ship" && sub == "printed":
		return conector.SituacaoEtiqueta{Pronta: true, Impressa: true}, nil
	case st == "ready_to_ship" && (sub == "ready_to_print" || sub == ""):
		return conector.SituacaoEtiqueta{Pronta: true}, nil
	case st == "ready_to_ship":
		return conector.SituacaoEtiqueta{Pronta: true, Impressa: strings.Contains(sub, "print")}, nil
	}
	return conector.SituacaoEtiqueta{Motivo: "A etiqueta ainda não está liberada (envio em «" + st + "»)."}, nil
}

func (c *Conector) Etiquetas(ctx context.Context, cr conector.Credencial, envios []string, formato string) (conector.Arquivo, error) {
	if len(envios) == 0 {
		return conector.Arquivo{}, &conector.ErrRegra{Codigo: "sem_envios", Msg: "Nenhum envio para a etiqueta."}
	}
	if len(envios) > maxEtiquetasML {
		return conector.Arquivo{}, &conector.ErrRegra{Codigo: "muitos_envios", Msg: "O Mercado Livre aceita até 50 etiquetas por vez."}
	}
	tipoML := "pdf"
	if formato == conector.EtiquetaZPL {
		tipoML = "zpl2"
	}
	r, err := c.fazerLimite(ctx, http.MethodGet, c.api+"/shipment_labels?"+url.Values{"shipment_ids": {strings.Join(envios, ",")}, "response_type": {tipoML}}.Encode(), cr.Acesso, "", nil, limiteArquivoEtiquetas)
	if err != nil {
		return conector.Arquivo{}, err
	}
	if err := traduzir(r); err != nil {
		return conector.Arquivo{}, err
	}
	inesperada := &conector.ErrIndisponivel{Msg: "O Mercado Livre devolveu uma etiqueta que o Nitrous não reconhece."}
	if formato == conector.EtiquetaZPL {
		txt, err := zplDoZip(r.corpo)
		if err != nil || !strings.Contains(txt, "^XA") {
			return conector.Arquivo{}, inesperada
		}
		return conector.Arquivo{Nome: "etiquetas.zpl", Tipo: "text/plain; charset=utf-8", Dados: []byte(txt)}, nil
	}
	if !bytes.HasPrefix(r.corpo, []byte("%PDF")) {
		return conector.Arquivo{}, inesperada
	}
	return conector.Arquivo{Nome: "etiquetas.pdf", Tipo: "application/pdf", Dados: r.corpo}, nil
}

// zplDoZip lê o ZPL que o Mercado Livre entrega num ZIP (um arquivo de texto); se o corpo já é texto, devolve como veio.
func zplDoZip(b []byte) (string, error) {
	if !bytes.HasPrefix(b, []byte("PK")) {
		return string(b), nil
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return "", err
	}
	nomes := make([]string, 0, len(z.File))
	porNome := map[string]*zip.File{}
	for _, f := range z.File {
		if !f.FileInfo().IsDir() {
			nomes = append(nomes, f.Name)
			porNome[f.Name] = f
		}
	}
	sort.Strings(nomes)
	var out strings.Builder
	for _, n := range nomes {
		if out.Len() > limiteArquivoEtiquetas {
			return "", errors.New("zpl grande demais")
		}
		rc, err := porNome[n].Open()
		if err != nil {
			return "", err
		}
		corpo, err := rede.LerCorpo(rc, limiteArquivoEtiquetas)
		_ = rc.Close()
		if errors.Is(err, rede.ErrCorpoGrande) {
			return "", errors.New("zpl grande demais")
		}
		if err != nil {
			return "", err
		}
		if out.Len()+len(corpo) > limiteArquivoEtiquetas {
			return "", errors.New("zpl grande demais")
		}
		out.Write(corpo)
		if !bytes.HasSuffix(corpo, []byte("\n")) {
			out.WriteString("\n")
		}
	}
	return out.String(), nil
}
