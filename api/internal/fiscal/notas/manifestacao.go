package notas

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"log/slog"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var eventosManifestacao = map[string]string{"ciencia": "210210", "confirmacao": "210200", "desconhecimento": "210220", "nao_realizada": "210240"}

func (s *Service) Manifestar(ctx context.Context, id uuid.UUID, in ManifestacaoInput) (NotaCompra, error) {
	if err := perms.Require(ctx, "fiscal.compras.editar"); err != nil {
		return NotaCompra{}, err
	}
	in.Justificativa = strings.TrimSpace(in.Justificativa)
	if eventosManifestacao[in.Tipo] == "" {
		return NotaCompra{}, apperr.InvalidMsg("Manifestação inválida.")
	}
	if in.Tipo == "nao_realizada" && (len([]rune(in.Justificativa)) < 15 || len([]rune(in.Justificativa)) > 255) {
		return NotaCompra{}, apperr.InvalidMsg("Informe justificativa de 15 a 255 caracteres.")
	}
	var atual NotaCompra
	var em fiscal.EmissorDestinatario
	var ev fiscal.Evento
	var repeticaoIncerta bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojaDaNotaCompra(ctx, tx, id); err != nil {
			return err
		}
		var desde *time.Time
		var pendente *string
		var eventoAnterior []byte
		if err := tx.QueryRow(ctx, `SELECT manifestacao_desde,manifestacao_pendente,manifestacao_evento FROM notas_compras WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&desde, &pendente, &eventoAnterior); err != nil {
			return err
		}
		// Pendência anterior é evidência durável de uma tentativa sem conclusão.
		repeticaoIncerta = pendente != nil
		var err error
		atual, err = obterCompra(ctx, tx, id)
		if err != nil {
			return err
		}
		if atual.Tipo != "nfe" {
			return apperr.InvalidMsg("A manifestação vale só para NF-e.")
		}
		if desde != nil && time.Since(*desde) < 2*time.Minute {
			return apperr.Conflict("Manifestação em envio. Aguarde.")
		}
		if pendente != nil && *pendente != in.Tipo {
			return apperr.Conflict("Repita primeiro o evento pendente para confirmar seu resultado na SEFAZ.")
		}
		if atual.ManifestacaoEnviada && (atual.Manifestacao != "ciencia" || in.Tipo == "ciencia") {
			return apperr.Conflict("Esta manifestação já foi enviada.")
		}
		cfg, err := lerConfig(ctx, tx, atual.LojaID, false)
		if err != nil {
			return err
		}
		var doc string
		if err = tx.QueryRow(ctx, `SELECT coalesce(cnpj,'') FROM lojas WHERE id=$1`, atual.LojaID).Scan(&doc); err != nil {
			return err
		}
		motor, err := s.emissorDaLoja(ctx, tx, cfg, 55, cfg.NFe.Ambiente)
		if err != nil {
			return err
		}
		var ok bool
		em, ok = motor.(fiscal.EmissorDestinatario)
		if !ok {
			return apperr.InvalidMsg("Emissor sem manifestação.")
		}
		ev = fiscal.Evento{Chave: atual.Chave, CNPJ: br.Doc(doc), Sequencia: 1, Data: time.Now(), Justificativa: in.Justificativa}
		if pendente != nil && len(eventoAnterior) > 0 {
			if err = json.Unmarshal(eventoAnterior, &ev); err != nil {
				return err
			}
			if ev.Justificativa != in.Justificativa {
				return apperr.Conflict("Repita a justificativa do evento pendente.")
			}
		}
		dados, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE notas_compras SET manifestacao_pendente=$2,manifestacao_desde=now(),manifestacao_evento=$3 WHERE id=$1`, id, in.Tipo, dados)
		return err
	})
	if err != nil {
		return NotaCompra{}, err
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
	defer cancel()
	r, envioErr := em.Manifestar(cctx, ev, eventosManifestacao[in.Tipo])
	if r.CStat == 573 && r.Protocolo == "" {
		if m := reNProtMotivo.FindStringSubmatch(r.XMotivo); len(m) > 1 {
			r.Protocolo = m[1]
		}
	}
	fim := context.WithoutCancel(ctx)
	err = s.db.Tx(fim, func(tx pgx.Tx) error {
		if envioErr != nil {
			_, e := tx.Exec(fim, `UPDATE notas_compras SET manifestacao_desde=NULL WHERE id=$1`, id)
			return e
		}
		// 573 sozinho não confirma protocolo: mantém pendência para conciliação.
		if (r.CStat != 135 && r.CStat != 136 && r.CStat != 573) || r.Protocolo == "" {
			// Só a rejeição da primeira tentativa permite mudar os dados. Uma
			// rejeição na repetição pode ocorrer antes da verificação de duplicidade
			// e não prova que a tentativa anterior deixou de ser registrada. Duplicidade
			// sem protocolo, falhas de serviço e respostas incompletas continuam
			// pendentes: o evento pode ter sido registrado na SEFAZ.
			if !repeticaoIncerta && (r.CStat >= 200 || r.CStat == 187 || r.CStat == 170) && r.CStat != 573 && !respostaIncerta(r) {
				_, e := tx.Exec(fim, `UPDATE notas_compras SET manifestacao_desde=NULL,manifestacao_pendente=NULL,manifestacao_evento=NULL,manifestacao_resposta=$2 WHERE id=$1`, id, string(r.XMLResposta))
				return e
			}
			_, e := tx.Exec(fim, `UPDATE notas_compras SET manifestacao_desde=NULL,manifestacao_resposta=$2 WHERE id=$1`, id, string(r.XMLResposta))
			return e
		}
		_, e := tx.Exec(fim, `UPDATE notas_compras SET manifestacao=$2,manifestacao_justificativa=NULLIF($3,''),manifestada_em=now(),manifestacao_enviada=true,manifestacao_protocolo=$4,manifestacao_resposta=$5,manifestacao_pendente=NULL,manifestacao_desde=NULL WHERE id=$1`, id, in.Tipo, in.Justificativa, r.Protocolo, string(r.XMLResposta))
		if e != nil {
			return e
		}
		return audit.Log(fim, tx, "nota_compra", id, "manifestada", map[string]any{"tipo": in.Tipo, "protocolo": r.Protocolo, "simulado": r.Simulado})
	})
	if err != nil {
		return NotaCompra{}, err
	}
	if envioErr != nil {
		return NotaCompra{}, apperr.Conflict("Envio sem confirmação. Repita o mesmo evento: " + envioErr.Error())
	}
	if (r.CStat != 135 && r.CStat != 136 && r.CStat != 573) || r.Protocolo == "" {
		return NotaCompra{}, apperr.Conflict(r.Mensagem())
	}
	err = s.db.Tx(fim, func(tx pgx.Tx) error { var e error; atual, e = obterCompra(fim, tx, id); return e })
	return atual, err
}

type EstadoDistribuicao struct {
	NSU     string    `json:"nsu"`
	MaxNSU  string    `json:"max_nsu"`
	Proxima time.Time `json:"proxima_consulta"`
}
type ResultadoDistribuicao struct {
	EstadoDistribuicao
	CStat      int    `json:"cstat"`
	Documentos int    `json:"documentos"`
	Mensagem   string `json:"mensagem"`
	emEspera   bool   // só para a consulta agendada: a loja ainda está no intervalo mínimo da SEFAZ
	reservada  bool   // só para a consulta agendada: a reserva do intervalo foi gravada (a partir daí um erro é da consulta, não da parada da API)
}

func (s *Service) ConsultarComprasSEFAZ(ctx context.Context) (ResultadoDistribuicao, error) {
	if err := perms.Require(ctx, "fiscal.compras.importar"); err != nil {
		return ResultadoDistribuicao{}, err
	}
	return s.consultarCompras(ctx)
}

// consultarCompras é a consulta por NSU da loja do principal, sem checar permissão: a manual (ConsultarComprasSEFAZ) e a agendada
// (distribuicao_agendada.go) passam por aqui.
func (s *Service) consultarCompras(ctx context.Context) (ResultadoDistribuicao, error) {
	var out ResultadoDistribuicao
	var emEspera bool
	loja := authctx.Atual(ctx).LojaID
	var em fiscal.EmissorDestinatario
	var doc, key string
	var estado EstadoDistribuicao
	salvar := func(ctx context.Context, tx pgx.Tx) error {
		b, _ := json.Marshal(estado)
		_, err := tx.Exec(ctx, `UPDATE fiscal_lojas SET distribuicao_estado=jsonb_set(distribuicao_estado,ARRAY[$2::text],$3::jsonb) WHERE loja_id=$1`, loja, key, b)
		return err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// Trava a loja fiscal antes de ler CNPJ e certificado, na mesma ordem do SalvarConfig:
		// uma troca de CNPJ em andamento termina antes desta leitura (sem corrida com a checagem do A1).
		if _, e := tx.Exec(ctx, `SELECT 1 FROM fiscal_lojas WHERE loja_id=$1 FOR UPDATE`, loja); e != nil {
			return e
		}
		cfg, e := lerConfig(ctx, tx, loja, false)
		if e != nil {
			return e
		}
		if e = tx.QueryRow(ctx, `SELECT coalesce(cnpj,'') FROM lojas WHERE id=$1`, loja).Scan(&doc); e != nil {
			return e
		}
		if br.Doc(doc) == "" { // PEN01-F05: loja sem CNPJ não consulta (antes: 500 ao ler NULL)
			return apperr.Invalid(map[string]string{"cnpj": "Informe o CNPJ da loja antes de consultar a SEFAZ."})
		}
		key = strconv.Itoa(cfg.NFe.Ambiente) + ":" + br.Doc(doc)
		// Antes de qualquer reserva: o A1 tem de ser do CNPJ da loja e o CNPJ não pode ter outra loja dona (qualquer empresa).
		msg, duplicado, e := s.bloqueioConsulta(ctx, tx, loja, cfg.NFe.Ambiente, doc)
		if e != nil {
			return e
		}
		if msg != "" {
			emEspera = duplicado
			e := apperr.Conflict(msg).(*apperr.Error)
			if !duplicado {
				e.Code = codigoDFeRecusa
			}
			return e
		}
		var raw []byte
		if e = tx.QueryRow(ctx, `SELECT coalesce(distribuicao_estado->$2,'{}'::jsonb) FROM fiscal_lojas WHERE loja_id=$1 FOR UPDATE`, loja, key).Scan(&raw); e != nil {
			return e
		}
		if e = json.Unmarshal(raw, &estado); e != nil {
			return e
		}
		if estado.Proxima.After(time.Now()) {
			emEspera = true
			return apperr.Conflict("Aguarde até " + estado.Proxima.In(brt).Format("15:04:05") + " para consultar novamente.")
		}
		if estado.NSU == "" {
			estado.NSU = "000000000000000"
		}
		motor, e := s.emissorDaLoja(ctx, tx, cfg, 55, cfg.NFe.Ambiente)
		if e != nil {
			return comCodigo(e, codigoDFeRecusa) // certificado ausente, vencido ou ilegível; a chave do servidor ausente já vem com código próprio
		}
		var ok bool
		em, ok = motor.(fiscal.EmissorDestinatario)
		if !ok {
			return apperr.InvalidMsg("Emissor sem distribuição.")
		}
		// Reserva durável protege contra consultas simultâneas e resposta perdida.
		estado.Proxima = time.Now().Add(time.Hour)
		return salvar(ctx, tx)
	})
	if err != nil {
		out.emEspera = emEspera
		return out, err
	}
	out.reservada = true
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
	defer cancel()
	r, err := em.Distribuir(cctx, br.Doc(doc), estado.NSU)
	out.CStat = r.CStat
	out.Mensagem = r.Motivo
	// A reserva anterior protege o envio em curso. Após receber a resposta
	// (inclusive consumo indevido ou timeout), a espera começa novamente daqui.
	// Persiste antes de importar: falha na importação também mantém uma hora inteira.
	estado.Proxima = time.Now().Add(time.Hour)
	fim := context.WithoutCancel(ctx)
	if e := s.db.Tx(fim, func(tx pgx.Tx) error { return salvar(fim, tx) }); e != nil {
		return out, e
	}
	if err != nil {
		return out, comCodigo(apperr.Conflict("Consulta sem confirmação; aguarde uma hora. "+err.Error()), codigoDFeIndisponivel)
	}
	if r.CStat != 137 && r.CStat != 138 {
		cod := codigoDFeRecusa
		if r.CStat == 656 { // consumo indevido: limite de consultas, vale a espera de 1 h já gravada
			cod = codigoDFeEspera
		}
		if r.CStat == 108 || r.CStat == 109 { // serviço paralisado (momentânea ou sem previsão)
			cod = codigoDFeIndisponivel
		}
		return out, comCodigo(apperr.Conflict(fmt.Sprintf("SEFAZ %d: %s", r.CStat, r.Motivo)), cod)
	}
	// Um documento que não serve à loja (ela é transportadora, aparece em autXML, o XML não é legível ou a importação o recusa) é
	// pulado e contado (X-52): abortar aqui deixava o NSU parado e a consulta de cada hora falhava sempre no mesmo documento. Só a
	// recusa de validação (apperr Invalid) pula; erro do banco ou da transação interrompe, para o NSU não passar de um documento que
	// não foi gravado. O documento pulado que é da loja como destinatária fica ao menos como resumo (chave), para alguém recuperá-lo.
	ignorados := 0
	ignorar := func(d fiscal.DocumentoDFe, motivo string) {
		ignorados++
		slog.InfoContext(ctx, "dfe: documento distribuído ignorado", "loja_id", loja, "nsu", d.NSU, "schema", d.Schema, "motivo", motivo)
	}
	resumirUmaVez := func(d fiscal.DocumentoDFe, r resumoDFe) error {
		// Data ilegível no documento não pode virar erro do banco (que interromperia a distribuição de vez): usa a de hoje.
		if len(r.Data) < 10 {
			r.Data = time.Now().In(brt).Format("2006-01-02")
		} else if _, e := time.Parse("2006-01-02", r.Data[:10]); e != nil {
			r.Data = time.Now().In(brt).Format("2006-01-02")
		}
		return s.db.Tx(fim, func(tx pgx.Tx) error {
			novoID := uuid.Must(uuid.NewV7())
			tag, e := tx.Exec(fim, `INSERT INTO notas_compras(id,tenant_id,loja_id,tipo,chave,numero,serie,emissao,fornecedor_documento,fornecedor_nome,valor_total,xml,busca,created_by,verificacao_xml) VALUES($1,app_tenant(),$2,'nfe',$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) ON CONFLICT(tenant_id,loja_id,chave) WHERE deleted_at IS NULL DO NOTHING`, novoID, loja, r.Chave, strings.TrimLeft(r.Chave[25:34], "0"), strings.TrimLeft(r.Chave[22:25], "0"), r.Data[:10], r.CNPJ, r.Nome, num.DecOuZero(r.Valor), string(d.XML), br.Normalize(r.Nome+" "+r.Chave), authctx.Atual(fim).AtorID(), sefaz.VerificarNFeRecebida(d.XML))
			if e != nil || tag.RowsAffected() == 0 {
				return e
			}
			return eventos.PublicarNaLoja(fim, tx, eventos.NotaCompraRecebida, novoID, &loja, map[string]any{"id": novoID, "chave": r.Chave, "loja_id": loja})
		})
	}
	// resumir tenta o resumo completo; se o banco recusar o dado (classe 22/23: texto inválido, número fora da faixa...), tenta de novo
	// sem o XML e sem o valor e, por fim, pula o documento: um documento quebrado não pode travar o NSU para sempre. Erro de conexão,
	// serialização ou cancelamento continua interrompendo (o NSU não passa de um documento que pode ser gravado depois).
	resumir := func(d fiscal.DocumentoDFe, r resumoDFe) error {
		e := resumirUmaVez(d, r)
		if !erroDeDado(e) {
			return e
		}
		d.XML, r.Valor = nil, "0"
		if e = resumirUmaVez(d, r); !erroDeDado(e) {
			return e
		}
		ignorar(d, "o banco recusou o documento: "+limpa(e.Error(), 200))
		return nil
	}
	// pularDaLoja guarda o resumo do documento recusado (quando a chave sai do XML) e conta o pulo.
	pularDaLoja := func(d fiscal.DocumentoDFe, r resumoDFe, motivo string) error {
		if r.Chave != "" {
			if e := resumir(d, r); e != nil {
				return e
			}
			motivo += " (armazenado como resumo)"
		}
		ignorar(d, motivo)
		return nil
	}
	for _, d := range r.Documentos {
		d.XML = limparXMLDistribuido(d.XML)
		if strings.HasPrefix(d.Schema, "procNFe") {
			l, e := lerNFeXML(d.XML)
			if e != nil {
				// Ilegível para a importação: o destinatário e a chave saem por busca simples, se der.
				rs, dest := resumoDoProcNFe(d.XML)
				if dest != "" && dest != br.Doc(doc) {
					ignorar(d, "a loja não é a destinatária")
					continue
				}
				if dest == "" {
					rs = resumoDFe{}
				}
				if e := pularDaLoja(d, rs, "XML ilegível: "+limpa(e.Error(), 200)); e != nil {
					return out, e
				}
				continue
			}
			if br.Doc(l.nfe.InfNFe.Dest.CNPJ) != br.Doc(doc) {
				ignorar(d, "a loja não é a destinatária")
				continue
			}
			// Atualiza resumo existente antes de recorrer à importação comum.
			verificacao := sefaz.VerificarNFeRecebida(d.XML)
			var atualizado bool
			e = s.db.Tx(fim, func(tx pgx.Tx) error {
				tag, e := tx.Exec(fim, `UPDATE notas_compras SET xml=$3, verificacao_xml=$4 WHERE loja_id=$1 AND chave=$2 AND deleted_at IS NULL`, loja, l.chave, string(d.XML), verificacao)
				atualizado = tag.RowsAffected() > 0
				return e
			})
			if e != nil && !erroDeDado(e) {
				return out, e
			}
			if e != nil {
				rs, _ := resumoDoProcNFe(d.XML)
				if e := pularDaLoja(d, rs, "atualização recusada: "+limpa(e.Error(), 200)); e != nil {
					return out, e
				}
				continue
			}
			if !atualizado {
				if _, e := s.importarNotaCompra(fim, ArquivoXML{Nome: d.NSU + ".xml", Conteudo: d.XML}, false); e != nil {
					if ae, ok := apperr.As(e); (!ok || ae.Kind != apperr.KindInvalid) && !erroDeDado(e) {
						return out, e
					}
					rs, _ := resumoDoProcNFe(d.XML)
					if e := pularDaLoja(d, rs, "importação recusada: "+limpa(msgErro(e), 200)); e != nil {
						return out, e
					}
					continue
				}
			}
		} else if strings.HasPrefix(d.Schema, "resNFe") {
			var resumo resumoDFe
			if e := xml.Unmarshal(d.XML, &resumo); e != nil {
				ignorar(d, "resumo ilegível")
				continue
			}
			if len(resumo.Chave) != 44 || len(resumo.Data) < 10 {
				ignorar(d, "resumo sem chave válida")
				continue
			}
			if e := resumir(d, resumo); e != nil {
				return out, e
			}
		}
	}
	estado.NSU, estado.MaxNSU = r.UltNSU, r.MaxNSU
	if r.CStat == 138 && r.UltNSU < r.MaxNSU {
		estado.Proxima = time.Now()
	}
	err = s.db.Tx(fim, func(tx pgx.Tx) error { return salvar(fim, tx) })
	out = ResultadoDistribuicao{EstadoDistribuicao: estado, CStat: r.CStat, Documentos: len(r.Documentos), Mensagem: r.Motivo}
	if ignorados > 0 {
		out.Mensagem = r.Motivo + " (" + texto.Plural(ignorados, "documento ignorado: não é nota", "documentos ignorados: não são notas") + " de compra desta loja como destinatária)"
	}
	return out, err
}

// limparXMLDistribuido tira do XML o que o Postgres recusa em texto: bytes UTF-8 inválidos e NUL.
func limparXMLDistribuido(b []byte) []byte {
	return []byte(strings.ReplaceAll(strings.ToValidUTF8(string(b), ""), "\x00", ""))
}

// erroDeDado diz se o erro é do Postgres por causa do dado (SQLSTATE classe 22, dado inválido, ou 23, violação de restrição), não da
// conexão ou da transação.
func erroDeDado(e error) bool {
	return e != nil && db.ClasseDeDado(e)
}

// resumoDFe: o que a loja guarda de um documento distribuído quando não há (ou não serve) o XML completo.
type resumoDFe struct {
	Chave string `xml:"chNFe"`
	CNPJ  string `xml:"CNPJ"`
	Nome  string `xml:"xNome"`
	Data  string `xml:"dhEmi"`
	Valor string `xml:"vNF"`
}

var (
	reChaveProc = regexp.MustCompile(`(?:<chNFe>|Id="NFe)(\d{44})`)
	reDestBloco = regexp.MustCompile(`(?s)<dest>(.*?)</dest>`)
	reEmitBloco = regexp.MustCompile(`(?s)<emit>(.*?)</emit>`)
	reTag       = func(nome string) *regexp.Regexp { return regexp.MustCompile(`<` + nome + `>([^<]*)</` + nome + `>`) }
	reXNome     = reTag("xNome")
	reCNPJ      = reTag("CNPJ")
	reDhEmi     = reTag("dhEmi")
	reVNF       = reTag("vNF")
	// protocolo da manifestação já registrada (cStat 573), que a SEFAZ manda só no xMotivo
	reNProtMotivo = regexp.MustCompile(`nProt[:= ]+([0-9]{15})`)
)

// resumoDoProcNFe tira de um procNFe que a importação não aceitou (ilegível ou recusado) a chave, o emitente e o destinatário por
// busca simples, sem depender do XML inteiro ser válido. Sem chave de 44 dígitos, volta vazio. dest: CNPJ do destinatário ("" se não achar).
func resumoDoProcNFe(b []byte) (resumoDFe, string) {
	var r resumoDFe
	dest := ""
	// Só dentro de <dest>…</dest>: destinatário com CPF ou idEstrangeiro não pode pegar o CNPJ da transportadora ou de autXML.
	if blk := reDestBloco.FindSubmatch(b); blk != nil {
		if m := reCNPJ.FindSubmatch(blk[1]); m != nil && len(m[1]) == 14 {
			dest = string(m[1])
		}
	}
	m := reChaveProc.FindSubmatch(b)
	if m == nil {
		return resumoDFe{}, dest
	}
	r.Chave = string(m[1])
	r.CNPJ = r.Chave[6:20]
	if e := reEmitBloco.FindSubmatch(b); e != nil {
		if n := reXNome.FindSubmatch(e[1]); n != nil {
			r.Nome = strings.TrimSpace(string(n[1]))
		}
		if c := reCNPJ.FindSubmatch(e[1]); c != nil {
			r.CNPJ = string(c[1])
		}
	}
	if d := reDhEmi.FindSubmatch(b); d != nil && len(d[1]) >= 10 {
		r.Data = string(d[1])
	} else {
		r.Data = "20" + r.Chave[2:4] + "-" + r.Chave[4:6] + "-01"
	}
	if v := reVNF.FindSubmatch(b); v != nil {
		r.Valor = string(v[1])
	}
	return r, dest
}
