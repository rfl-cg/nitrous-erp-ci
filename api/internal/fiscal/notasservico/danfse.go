package notasservico

import (
	"bytes"
	"context"
	"encoding/xml"
	"html/template"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/fiscal/danfse"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// O DANFSe é gerado a partir do XML da NFS-e autorizada (resposta da Sefin, guardada em notas_servico.xml), no pacote danfse
// (NT 008 v1.02). Este arquivo só reúne o que o banco acrescenta: situação local (cancelada), logomarca e os dados que o XML da
// NFS-e do emissor simulado não traz. A API pública de DANFSe da Receita foi descontinuada (NT 008/2026).

// DANFSe devolve o documento auxiliar em HTML A4, pronto para imprimir (ou salvar em PDF pelo navegador).
func (s *Service) DANFSe(ctx context.Context, id uuid.UUID) ([]byte, string, error) {
	if err := perms.ExigirImpressao(ctx, "fiscal.nfse"); err != nil {
		return nil, "", err
	}
	doc, nome, err := s.documentoDANFSe(ctx, id)
	if err != nil {
		return nil, "", err
	}
	html, err := doc.HTML()
	if err != nil {
		return nil, "", err
	}
	return html, nome + ".html", nil
}

// DANFSePDF devolve o mesmo documento em PDF (anexo do e-mail ao tomador).
func (s *Service) DANFSePDF(ctx context.Context, id uuid.UUID) ([]byte, string, error) {
	if err := perms.ExigirImpressao(ctx, "fiscal.nfse"); err != nil {
		return nil, "", err
	}
	return s.danfsePDF(ctx, id)
}

// danfsePDF é o documento sem a trava de impressão (anexo do e-mail ao tomador).
func (s *Service) danfsePDF(ctx context.Context, id uuid.UUID) ([]byte, string, error) {
	doc, nome, err := s.documentoDANFSe(ctx, id)
	if err != nil {
		return nil, "", err
	}
	pdf, err := doc.PDF()
	if err != nil {
		return nil, "", err
	}
	return pdf, nome + ".pdf", nil
}

// documentoDANFSe monta o modelo de apresentação do DANFSe (sem extensão no nome do arquivo).
func (s *Service) documentoDANFSe(ctx context.Context, id uuid.UUID) (*danfse.Documento, string, error) {
	if err := perms.Require(ctx, "fiscal.nfse.ver"); err != nil {
		return nil, "", err
	}
	return s.montarDANFSe(ctx, id)
}

// montarDANFSe é o documento sem a conferência de permissão: a tela passa por documentoDANFSe e o link público já resolveu a
// empresa e a nota pelo token.
func (s *Service) montarDANFSe(ctx context.Context, id uuid.UUID) (*danfse.Documento, string, error) {
	var n NotaServico
	var xmlNFSe string
	var ap danfse.Apoio
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if n, err = s.lerNota(ctx, tx, id, false); err != nil {
			return err
		}
		logo, err := cadastros.LogoNaTransacao(ctx, tx, s.arquivos, n.LojaID)
		if err != nil {
			return err
		}
		cfg, err := s.lerConfig(ctx, tx, n.LojaID, false)
		if err != nil {
			return err
		}
		var lg, num, comp, bai, cid, uf, cep, tel, email string
		if err := tx.QueryRow(ctx, `SELECT logradouro, numero, complemento, bairro, cidade, uf, cep, telefone, email FROM fiscal_lojas WHERE loja_id = $1`, n.LojaID).
			Scan(&lg, &num, &comp, &bai, &cid, &uf, &cep, &tel, &email); err != nil {
			return err
		}
		var xmlDPS string
		var substituida bool
		if n.Status == Cancelada {
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM notas_servico WHERE substitui_id = $1 AND autorizada_em IS NOT NULL)`, id).Scan(&substituida); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `SELECT coalesce(xml_dps,''), coalesce(xml,'') FROM notas_servico WHERE id = $1`, id).Scan(&xmlDPS, &xmlNFSe); err != nil {
			return err
		}
		xmlNFSe = xmlParaDANFSe(xmlNFSe, xmlDPS, n.Chave)
		ap = danfse.Apoio{
			Chave: n.Chave, NumeroNFSe: n.NumeroNFSe, Ambiente: n.Ambiente, Simulada: n.Simulada, Cancelada: n.Status == Cancelada && !substituida, Substituida: substituida,
			BC: n.Totais.Base, ISS: n.Totais.ISS, Aliquota: n.AliquotaISS, TotalRetido: n.Totais.Retido, Liquido: n.Totais.Liquido,
			Logo:             template.URL(logo), // Conteúdo PNG/JPG validado pelo service de upload.
			InfoComplementar: infoComplementar(cfg.InfoComplementar, n.Informacoes),
			Emitente: danfse.Pessoa{Nome: cfg.Empresa.RazaoSocial, Documento: br.Doc(cfg.Empresa.CNPJ), IM: cfg.IM, Telefone: tel, Email: email,
				Logradouro: lg, Numero: num, Complemento: comp, Bairro: bai, CMun: cfg.Empresa.CodigoMunicipio, CEP: cep, Municipio: cid, UF: uf},
			Municipios: map[string]danfse.Mun{},
		}
		// O XML traz só o código IBGE nos endereços: os nomes que o banco já sabe (loja, tomador, incidência) resolvem os códigos.
		if c := cfg.Empresa.CodigoMunicipio; c != "" {
			ap.Municipios[c] = danfse.Mun{Nome: cid, UF: uf}
		}
		if t := n.Tomador; t != nil && t.CodigoMunicipio != "" {
			ap.Municipios[t.CodigoMunicipio] = danfse.Mun{Nome: t.Cidade, UF: t.UF}
		}
		if n.MunicipioIncidencia != "" {
			if _, ok := ap.Municipios[n.MunicipioIncidencia]; !ok {
				ap.Municipios[n.MunicipioIncidencia] = danfse.Mun{Nome: n.MunicipioNome}
			}
			ap.Incidencia = danfse.Mun{Nome: n.MunicipioNome}
		}
		if n.AutorizadaEm != nil {
			ap.ProcessadaEm = n.AutorizadaEm.In(brt).Format(time.RFC3339)
		}
		if n.CanceladaEm != nil {
			ap.CanceladaEm = br.DataHoraBREm(*n.CanceladaEm)
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	// Rascunho, nota enviada sem resposta e reprovada não têm NFS-e: o documento auxiliar seria de uma nota que não existe.
	if n.Status != Aprovada && n.Status != Cancelada {
		return nil, "", apperr.Conflict("O DANFSe só existe para NFS-e aprovada ou cancelada.")
	}
	doc, err := danfse.Gerar([]byte(xmlNFSe), ap)
	if err != nil {
		return nil, "", apperr.Conflict("O XML armazenado da NFS-e não pôde ser lido para o DANFSe: " + err.Error())
	}
	nome := "DANFSe-" + n.NumeroNFSe
	if n.NumeroNFSe == "" {
		nome = "DANFSe-DPS-" + strconv.FormatInt(n.Numero, 10)
	}
	return doc, nome, nil
}

// xmlParaDANFSe devolve o XML da NFS-e a imprimir: o autorizado, ou, se o guardado não traz a DPS (nota antiga), a DPS enviada
// embrulhada num infNFSe, que é o que o DANFSe consegue ler.
func xmlParaDANFSe(xmlNFSe, xmlDPS, chave string) string {
	if reInfDPS.MatchString(xmlNFSe) || strings.TrimSpace(xmlDPS) == "" {
		return xmlNFSe
	}
	dps := strings.TrimSpace(xmlDPS)
	if i := strings.Index(dps, "?>"); strings.HasPrefix(dps, "<?xml") && i >= 0 { // sem a declaração XML, que não vale dentro do elemento
		dps = strings.TrimSpace(dps[i+2:])
	}
	var id bytes.Buffer
	_ = xml.EscapeText(&id, []byte(chave))
	return `<NFSe><infNFSe Id="NFS` + id.String() + `">` + dps + `</infNFSe></NFSe>`
}

// reInfDPS acha o elemento infDPS com ou sem prefixo de namespace (ex.: <nfse:infDPS).
var reInfDPS = regexp.MustCompile(`<([A-Za-z0-9_]+:)?infDPS[\s>]`)
