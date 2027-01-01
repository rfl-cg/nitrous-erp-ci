package notas

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
)

// NotaExportacao é o grupo ZA «exporta» da NF-e (leiaute 4.00; MOC 7.0, Anexo I, ZA01 a ZA04): por onde a mercadoria deixa o País.
// Só vale na NF-e de saída com destino no exterior (rejeições 356 e 814) e com a chave da empresa ligada (RecursosNFe).
type NotaExportacao struct {
	UFSaida       string `json:"uf_saida" minLength:"0" maxLength:"2" doc:"UF de embarque ou de transposição de fronteira (UFSaidaPais); «EX» não é aceito"`
	LocalEmbarque string `json:"local_embarque" minLength:"0" maxLength:"60" doc:"Local de embarque ou de transposição de fronteira (xLocExporta)"`
	LocalDespacho string `json:"local_despacho,omitempty" required:"false" maxLength:"60" doc:"Local de despacho, o recinto alfandegado (xLocDespacho); vazio não informa"`
}

const msgExportacaoDesligada = "O local de embarque da NF-e está desativado. O administrador pode ativá-lo em Fiscal › Impostos e certificado › Configurações."

// normalizarExportacao limpa e confere o local de embarque na gravação do rascunho. Vazio = sem o grupo.
func normalizarExportacao(ctx context.Context, tx pgx.Tx, f apperr.Fields, e *NotaExportacao, modelo, tipoOperacao, destino int) (*NotaExportacao, error) {
	if e == nil {
		return nil, nil
	}
	out := NotaExportacao{UFSaida: strings.ToUpper(strings.TrimSpace(e.UFSaida)), LocalEmbarque: limpa(e.LocalEmbarque, 0), LocalDespacho: limpa(e.LocalDespacho, 0)}
	if out == (NotaExportacao{}) {
		return nil, nil
	}
	if modelo != NFe || tipoOperacao != 1 || destino != 3 {
		f.Add("exportacao", "O local de embarque só vale na NF-e de saída com destino no exterior.")
		return &out, nil
	}
	recursos, err := recursosNFe(ctx, tx)
	if err != nil {
		return nil, err
	}
	if !recursos.LocalEmbarque {
		f.Add("exportacao", msgExportacaoDesligada)
		return &out, nil
	}
	if !br.UFValida(out.UFSaida) {
		f.Add("exportacao.uf_saida", "Informe o estado de embarque.")
	}
	if n := utf8.RuneCountInString(out.LocalEmbarque); n < 1 || n > 60 {
		f.Add("exportacao.local_embarque", "Informe o local de embarque (até 60 caracteres).")
	}
	if utf8.RuneCountInString(out.LocalDespacho) > 60 {
		f.Add("exportacao.local_despacho", "O local de despacho deve ter até 60 caracteres.")
	}
	return &out, nil
}

func (e *NotaExportacao) paraMotor() *fiscal.Exportacao {
	if e == nil {
		return nil
	}
	return &fiscal.Exportacao{UFSaida: e.UFSaida, LocalEmbarque: e.LocalEmbarque, LocalDespacho: e.LocalDespacho}
}

// exportacaoJSON é o valor da coluna notas_fiscais.exportacao: NULL sem o grupo.
func exportacaoJSON(e *NotaExportacao) []byte {
	if e == nil {
		return nil
	}
	b, _ := json.Marshal(e)
	return b
}
