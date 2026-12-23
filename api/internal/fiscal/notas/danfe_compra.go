package notas

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/nfexml"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/perms"
)

// DanfeCompraPDF imprime o DANFE do fornecedor a partir do XML guardado em Notas de compras, com o mesmo desenho das notas
// emitidas. Exige ver as notas de compra e o mesmo que imprimir uma nota fiscal (fiscal.notas.ver, sem a impressão negada).
func (s *Service) DanfeCompraPDF(ctx context.Context, id uuid.UUID) (ArquivoDanfe, error) {
	for _, p := range []string{"fiscal.compras.ver", "fiscal.notas.ver"} {
		if err := perms.Require(ctx, p); err != nil {
			return ArquivoDanfe{}, err
		}
	}
	if err := perms.ExigirImpressao(ctx, "fiscal.notas"); err != nil {
		return ArquivoDanfe{}, err
	}
	var d Danfe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojaDaNotaCompra(ctx, tx, id); err != nil {
			return err
		}
		var conteudo, tipo string
		var loja uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT xml, tipo, loja_id FROM notas_compras WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&conteudo, &tipo, &loja); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Nota de compra")
			}
			return err
		}
		if tipo != "nfe" {
			return apperr.InvalidMsg("Só a nota de produtos (NF-e) tem DANFE.")
		}
		var err error
		d, err = s.danfeDoXML(ctx, loja, []byte(conteudo))
		return err
	})
	if err != nil {
		return ArquivoDanfe{}, err
	}
	return arquivoDanfe(d)
}

// danfeDoXML monta o DANFE do XML recebido: a mesma leitura da importação (notaDoXML) e a mesma cópia das notas emitidas.
func (s *Service) danfeDoXML(ctx context.Context, loja uuid.UUID, conteudo []byte) (Danfe, error) {
	if l, err := nfexml.Ler(conteudo); err == nil && l.Raiz == "resNFe" {
		return Danfe{}, apperr.InvalidMsg("Desta nota a SEFAZ só enviou o resumo. O DANFE sai depois que o XML completo chegar (registre a ciência da operação e consulte de novo).")
	}
	l, err := lerNFeXML(conteudo)
	if err != nil {
		return Danfe{}, err
	}
	n, _, err := s.notaDoXML(ctx, l, loja, conteudo)
	if err != nil {
		return Danfe{}, err
	}
	ide := l.nfe.InfNFe.Ide
	if t, e := time.Parse(time.RFC3339, ide.DhSai); e == nil {
		n.DataSaida = &t
	}
	if !l.recebida.IsZero() {
		n.AutorizadaEm = &l.recebida
	}
	if (fiscal.Retorno{CStat: l.cstat}).Denegada() {
		n.Status = "denegada"
	}
	d := dadosDanfe(n)
	e := l.nfe.InfNFe.Emit
	end := strings.TrimSpace(e.End.Lgr + ", " + e.End.Nro)
	if e.End.Cpl != "" {
		end += " - " + e.End.Cpl
	}
	fantasia := e.XFant
	if fantasia == "" {
		fantasia = e.XNome
	}
	d.Emitente = DanfeParte{Nome: e.XNome, Fantasia: fantasia, Documento: e.CNPJ + e.CPF, IE: e.IE, Endereco: end, Bairro: e.End.Bairro, Municipio: e.End.XMun, UF: e.End.UF, CEP: e.End.CEP, Telefone: e.End.Fone}
	d.InfoComplementar, d.Vias = n.InfoComplementar, 1 // o texto é o que o fornecedor pôs no XML
	aplicarRTC(&d, string(conteudo))
	d.QRCode, d.URLConsulta = textoXML(reQR, string(conteudo)), textoXML(reURLCh, string(conteudo))
	switch {
	case n.Status == "denegada":
		d.Aviso = "USO DENEGADO — SEM VALOR FISCAL"
	case !l.autorizada():
		d.Aviso = "XML SEM PROTOCOLO DE AUTORIZAÇÃO — SEM VALOR FISCAL"
	case n.Ambiente == 2:
		d.Aviso = "AMBIENTE DE HOMOLOGAÇÃO — SEM VALOR FISCAL"
	}
	return d, nil
}
