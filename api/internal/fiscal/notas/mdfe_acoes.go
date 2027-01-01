package notas

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

const colunasMDFe = `m.id, m.loja_id, m.entrega_id, e.numero, m.serie, m.numero, m.ambiente::int, m.status, coalesce(m.chave,''), m.cstat, m.motivo, coalesce(m.protocolo,''),
	coalesce(m.protocolo_encerramento,''), coalesce(m.protocolo_cancelamento,''), m.uf_inicio, m.uf_fim, m.placa, m.reboques, m.condutores, m.lacres, m.peso_kg::text, m.valor_carga::text,
	m.qtd_nfe, m.simulado, m.emissao, m.autorizado_em, m.encerrado_em, m.cancelado_em`

func lerLinhaMDFe(row pgx.Row) (MDFeDocumento, error) {
	var d MDFeDocumento
	var cond []byte
	err := row.Scan(&d.ID, &d.LojaID, &d.EntregaID, &d.EntregaNumero, &d.Serie, &d.Numero, &d.Ambiente, &d.Status, &d.Chave, &d.CStat, &d.Motivo, &d.Protocolo,
		&d.ProtocoloEncerramento, &d.ProtocoloCancelamento, &d.UFInicio, &d.UFFim, &d.Placa, &d.Reboques, &cond, &d.Lacres, &d.PesoKG, &d.ValorCarga,
		&d.QtdNFe, &d.Simulado, &d.Emissao, &d.AutorizadoEm, &d.EncerradoEm, &d.CanceladoEm)
	if err != nil {
		return d, err
	}
	if err := db.DecodificarJSON(cond, &d.Condutores, "mdfe_documentos.condutores"); err != nil {
		return d, err
	}
	if d.Condutores == nil {
		d.Condutores = []MDFeCondutor{}
	}
	if d.Reboques == nil {
		d.Reboques = []string{}
	}
	if d.Lacres == nil {
		d.Lacres = []string{}
	}
	if d.AutorizadoEm != nil && d.Status == "autorizado" {
		t := d.AutorizadoEm.Add(mdfePrazoCancelamento)
		d.PodeCancelarAte = &t
	}
	return d, nil
}

// lerMDFe lê o manifesto com os itens e os eventos (a visibilidade é da RLS e da loja).
func (s *Service) lerMDFe(ctx context.Context, tx pgx.Tx, id uuid.UUID) (MDFeDocumento, error) {
	d, err := lerLinhaMDFe(tx.QueryRow(ctx, `SELECT `+colunasMDFe+` FROM mdfe_documentos m LEFT JOIN entregas e ON e.id = m.entrega_id WHERE m.id = $1`, id))
	if err == pgx.ErrNoRows {
		return d, apperr.NotFound("MDF-e")
	}
	if err != nil {
		return d, err
	}
	if _, err = perms.LojaAlvo(ctx, tx, d.LojaID); err != nil {
		return MDFeDocumento{}, apperr.NotFound("MDF-e")
	}
	rows, err := tx.Query(ctx, `SELECT nota_id, chave, municipio_codigo, municipio_nome, uf, valor::text FROM mdfe_itens WHERE mdfe_id = $1 ORDER BY municipio_nome, chave`, id)
	if err != nil {
		return d, err
	}
	d.Itens = []MDFeItem{}
	for rows.Next() {
		var it MDFeItem
		if err := rows.Scan(&it.NotaID, &it.Chave, &it.MunicipioCodigo, &it.Municipio, &it.UF, &it.Valor); err != nil {
			rows.Close()
			return d, err
		}
		d.Itens = append(d.Itens, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return d, err
	}
	ev, err := tx.Query(ctx, `SELECT id, tipo, sequencia, aceito, cstat, motivo, coalesce(protocolo,''), dados, created_at FROM mdfe_eventos WHERE mdfe_id = $1 ORDER BY created_at, sequencia`, id)
	if err != nil {
		return d, err
	}
	defer ev.Close()
	d.Eventos = []MDFeEventoRegistro{}
	for ev.Next() {
		var e MDFeEventoRegistro
		var dados []byte
		if err := ev.Scan(&e.ID, &e.Tipo, &e.Sequencia, &e.Aceito, &e.CStat, &e.Motivo, &e.Protocolo, &dados, &e.CriadoEm); err != nil {
			return d, err
		}
		if err := db.DecodificarJSON(dados, &e.Dados, "mdfe_eventos.dados"); err != nil {
			return d, err
		}
		d.Eventos = append(d.Eventos, e)
	}
	return d, ev.Err()
}

// ObterMDFe devolve o manifesto com itens e eventos.
func (s *Service) ObterMDFe(ctx context.Context, id uuid.UUID) (MDFeDocumento, error) {
	if err := perms.Require(ctx, "fiscal.mdfe.ver"); err != nil {
		return MDFeDocumento{}, err
	}
	var out MDFeDocumento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		out, e = s.lerMDFe(ctx, tx, id)
		return e
	})
	return out, err
}

// ListarMDFe lista os manifestos das lojas do usuário, do mais novo ao mais antigo.
func (s *Service) ListarMDFe(ctx context.Context, fl MDFeFiltro) (MDFePagina, error) {
	if err := perms.Require(ctx, "fiscal.mdfe.ver"); err != nil {
		return MDFePagina{}, err
	}
	if fl.Page < 1 {
		fl.Page = 1
	}
	if fl.PerPage < 1 {
		fl.PerPage = 25
	}
	out := MDFePagina{Items: []MDFeDocumento{}, Page: fl.Page, PerPage: fl.PerPage}
	f := apperr.Fields{}
	entrega, temEntrega := db.IDFiltro(f, "entrega_id", fl.EntregaID)
	if err := f.Err(); err != nil {
		return MDFePagina{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := db.NovasCondicoes()
		ids, filtrar, err := perms.FiltroLojas(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		if filtrar {
			c.Add("m.loja_id = ANY(?)", ids)
		}
		if fl.Status != "" {
			c.Add("m.status = ?", fl.Status)
		}
		if temEntrega {
			c.Add("m.entrega_id = ?", entrega)
		}
		if err := c.Buscar(ctx, tx, "mdfe_documentos m", busca.Colunas{Codigo: []string{"m.numero::text", "m.chave", "m.placa"}}, fl.Q); err != nil {
			return err
		}
		w := " " + c.Clausula()
		args := c.Args
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM mdfe_documentos m`+w, args...).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colunasMDFe+` FROM mdfe_documentos m LEFT JOIN entregas e ON e.id = m.entrega_id`+w+
			` ORDER BY m.created_at DESC, m.numero DESC`+(db.Janela{Page: fl.Page, Per: fl.PerPage}).SQL(), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			d, err := lerLinhaMDFe(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, d)
		}
		return rows.Err()
	})
	return out, err
}

// documentoParaAcao trava o manifesto e devolve seus dados e o cliente do motor. Quem chama fecha o cliente.
type preparoAcaoMDFe struct {
	doc      MDFeDocumento
	xml      string
	cli      clienteMDFe
	simulado bool
	cfg      FiscalConfig
}

func (s *Service) prepararAcaoMDFe(ctx context.Context, id uuid.UUID, statusOK ...string) (preparoAcaoMDFe, error) {
	var p preparoAcaoMDFe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var lojaID uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT loja_id FROM mdfe_documentos WHERE id=$1 FOR UPDATE`, id).Scan(&lojaID); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("MDF-e")
			}
			return err
		}
		d, err := s.lerMDFe(ctx, tx, id)
		if err != nil {
			return err
		}
		p.doc = d
		if len(statusOK) > 0 {
			ok := false
			for _, st := range statusOK {
				ok = ok || d.Status == st
			}
			if !ok {
				return apperr.Conflict("Esta ação não se aplica a um MDF-e " + nomeStatusMDFe(d.Status) + ".")
			}
		}
		if d.Chave == "" {
			return apperr.Conflict("Este MDF-e não tem chave de acesso.")
		}
		if err := tx.QueryRow(ctx, `SELECT coalesce(xml,'') FROM mdfe_documentos WHERE id=$1`, id).Scan(&p.xml); err != nil {
			return err
		}
		if p.cfg, err = lerConfig(ctx, tx, d.LojaID, false); err != nil {
			return err
		}
		p.cli, p.simulado, err = s.clienteMDFeDaLoja(ctx, tx, p.cfg)
		return err
	})
	return p, err
}

func nomeStatusMDFe(st string) string {
	return map[string]string{"pendente": "pendente de confirmação", "autorizado": "autorizado", "rejeitado": "rejeitado", "encerrado": "encerrado", "cancelado": "cancelado"}[st]
}

// ConsultarMDFe consulta a situação pela chave e acerta o manifesto: confirma a autorização que a resposta perdeu, e registra
// o cancelamento ou o encerramento feitos por fora (pelo Portal ou em outro sistema).
func (s *Service) ConsultarMDFe(ctx context.Context, id uuid.UUID) (MDFeDocumento, error) {
	if err := perms.Require(perms.SemPlano(ctx), "fiscal.mdfe.emitir"); err != nil {
		return MDFeDocumento{}, err
	}
	p, err := s.prepararAcaoMDFe(ctx, id)
	if err != nil {
		return MDFeDocumento{}, err
	}
	defer p.cli.Close()
	bg := context.WithoutCancel(ctx)
	cctx, cancel := context.WithTimeout(bg, 60*time.Second)
	defer cancel()
	r, err := p.cli.ConsultarMDFe(cctx, p.doc.Chave)
	if err != nil {
		return MDFeDocumento{}, apperr.Conflict("Não foi possível consultar a SEFAZ: " + limpa(err.Error(), 300) + ".")
	}
	var out MDFeDocumento
	err = s.db.Tx(bg, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(bg, `SELECT status FROM mdfe_documentos WHERE id=$1 FOR UPDATE`, id).Scan(&status); err != nil {
			return err
		}
		switch r.CStat {
		case sefaz.CStatMDFeAutorizado, sefaz.CStatMDFeCancelado, sefaz.CStatMDFeEncerrado:
			if status == "pendente" || status == "rejeitado" {
				proc := ""
				if len(r.XMLProt) > 0 && p.xml != "" {
					if b, e := sefaz.MontarProcMDFe([]byte(p.xml), r.XMLProt); e == nil {
						proc = string(b)
					}
				}
				if _, err := tx.Exec(bg, `UPDATE mdfe_documentos SET status='autorizado', cstat=100, motivo=$2, protocolo=$3, xml_proc=nullif($4,''), autorizado_em=coalesce($5, now()), updated_at=now() WHERE id=$1`,
					id, "Autorizado o uso do MDF-e (confirmado pela consulta)", r.Protocolo, proc, num.TempoOuNil(r.Autorizado)); err != nil {
					return err
				}
				if err := audit.Log(bg, tx, "mdfe", id, "autorizado_pela_consulta", map[string]any{"protocolo": r.Protocolo}); err != nil {
					return err
				}
				status = "autorizado"
			}
			novo := map[int]string{sefaz.CStatMDFeCancelado: "cancelado", sefaz.CStatMDFeEncerrado: "encerrado"}[r.CStat]
			if novo != "" && status == "autorizado" {
				proto := ""
				for _, e := range r.Eventos {
					if (novo == "cancelado" && e.Tipo == "110111") || (novo == "encerrado" && e.Tipo == "110112") {
						proto = e.Protocolo
					}
				}
				col, em := "protocolo_encerramento", "encerrado_em"
				if novo == "cancelado" {
					col, em = "protocolo_cancelamento", "cancelado_em"
				}
				if _, err := tx.Exec(bg, `UPDATE mdfe_documentos SET status=$2, `+col+`=nullif($3,''), `+em+`=now(), updated_at=now() WHERE id=$1`, id, novo, proto); err != nil {
					return err
				}
				if err := audit.Log(bg, tx, "mdfe", id, novo+"_pela_consulta", map[string]any{"protocolo": proto}); err != nil {
					return err
				}
			}
		case sefaz.CStatMDFeNaoConsta:
			// a SEFAZ não conhece o manifesto: o envio se perdeu. Pendente vira rejeitado para não travar a carga e a placa;
			// se a autorização aparecer depois, uma nova consulta o promove de volta a autorizado (acima).
			if status == "pendente" {
				if _, err := tx.Exec(bg, `UPDATE mdfe_documentos SET status='rejeitado', cstat=$2, motivo=$3, updated_at=now() WHERE id=$1 AND status='pendente'`,
					id, r.CStat, "Consulta: "+textoCStatMDFe(r)); err != nil {
					return err
				}
				if err := audit.Log(bg, tx, "mdfe", id, "rejeitado_pela_consulta", map[string]any{"cstat": r.CStat}); err != nil {
					return err
				}
				break
			}
			fallthrough
		default:
			if _, err := tx.Exec(bg, `UPDATE mdfe_documentos SET motivo=$2, updated_at=now() WHERE id=$1`, id, "Consulta: "+textoCStatMDFe(r)); err != nil {
				return err
			}
		}
		var e error
		out, e = s.lerMDFe(bg, tx, id)
		return e
	})
	return out, err
}

// atualizarAutorizadoMDFe roda o UPDATE de um evento aceito, que só vale para o manifesto ainda «autorizado»: se outra ação
// (outro encerramento ou cancelamento, ou a consulta) já mudou o status, nada é gravado e a ação perde com um conflito.
func atualizarAutorizadoMDFe(bg context.Context, tx pgx.Tx, sql string, args ...any) error {
	tag, err := tx.Exec(bg, sql, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperr.Conflict("O MDF-e mudou de situação enquanto a ação era enviada. Consulte o MDF-e.")
	}
	return nil
}

func (s *Service) registrarEventoMDFe(bg context.Context, tx pgx.Tx, id uuid.UUID, tipo string, seq int, aceito bool, r sefaz.RetornoMDFe, dados map[string]any) error {
	b, _ := json.Marshal(dados)
	var proc *string
	if len(r.XMLProc) > 0 {
		x := string(r.XMLProc)
		proc = &x
	}
	_, err := tx.Exec(bg, `INSERT INTO mdfe_eventos (mdfe_id, tipo, sequencia, aceito, cstat, motivo, protocolo, dados, xml_proc, criado_por) VALUES ($1,$2,$3,$4,$5,$6,nullif($7,''),$8,$9,$10)`,
		id, tipo, seq, aceito, r.CStat, limpa(r.XMotivo, 300), r.Protocolo, b, proc, autorMDFe(bg))
	return err
}

// enviarEventoMDFe manda o evento e grava o resultado; atualiza devolve a mudança no manifesto quando o evento é aceito.
func (s *Service) enviarEventoMDFe(ctx context.Context, p preparoAcaoMDFe, ev sefaz.EventoMDFe, dados map[string]any, atualiza func(bg context.Context, tx pgx.Tx, r sefaz.RetornoMDFe) error) (MDFeDocumento, sefaz.RetornoMDFe, error) {
	defer p.cli.Close()
	bg := context.WithoutCancel(ctx)
	cctx, cancel := context.WithTimeout(bg, 60*time.Second)
	defer cancel()
	r, err := p.cli.EventoMDFe(cctx, ev)
	if err != nil {
		return MDFeDocumento{}, r, apperr.Conflict("Não foi possível confirmar com a SEFAZ: " + limpa(err.Error(), 300) + ". Consulte o MDF-e antes de tentar novamente.")
	}
	aceito := sefaz.EventoMDFeRegistrado(r.CStat)
	var out MDFeDocumento
	err = s.db.Tx(bg, func(tx pgx.Tx) error {
		if err := s.registrarEventoMDFe(bg, tx, p.doc.ID, ev.Tipo, ev.Sequencia, aceito, r, dados); err != nil {
			return db.UnicaEmConflito(err, "Este evento já foi registrado por outra ação. Consulte o MDF-e.")
		}
		if aceito {
			if err := atualiza(bg, tx, r); err != nil {
				return err
			}
		}
		acao := map[string]string{"110111": "cancelamento", "110112": "encerramento", "110114": "inclusao_condutor"}[ev.Tipo]
		if !aceito {
			acao += "_recusado"
		}
		if err := audit.Log(bg, tx, "mdfe", p.doc.ID, acao, map[string]any{"cstat": r.CStat, "motivo": limpa(r.XMotivo, 300), "protocolo": r.Protocolo}); err != nil {
			return err
		}
		var e error
		out, e = s.lerMDFe(bg, tx, p.doc.ID)
		return e
	})
	return out, r, err
}

// EncerrarMDFe registra o fim da viagem (evento 110112). Sem informar, usa o município e a UF da última entrega.
func (s *Service) EncerrarMDFe(ctx context.Context, id uuid.UUID, in MDFeEncerrarInput) (MDFeDocumento, error) {
	if err := perms.Require(perms.SemPlano(ctx), "fiscal.mdfe.emitir"); err != nil {
		return MDFeDocumento{}, err
	}
	p, err := s.prepararAcaoMDFe(ctx, id, "autorizado")
	if err != nil {
		return MDFeDocumento{}, err
	}
	uf, mun := strings.ToUpper(strings.TrimSpace(in.UF)), br.Digits(in.MunicipioCodigo)
	if mun == "" || uf == "" {
		// o último município de descarregamento do manifesto (a ordem das entregas)
		if n := len(p.doc.Itens); n > 0 {
			uf, mun = p.doc.Itens[n-1].UF, p.doc.Itens[n-1].MunicipioCodigo
			for _, it := range p.doc.Itens {
				if it.UF == p.doc.UFFim {
					uf, mun = it.UF, it.MunicipioCodigo
				}
			}
		}
	}
	if len(mun) != 7 || uf == "" || mun[:2] != br.CodigoUF(uf) {
		p.cli.Close()
		return MDFeDocumento{}, apperr.Invalid(map[string]string{"municipio_codigo": "Informe o município (código IBGE de 7 dígitos) e a UF onde a viagem terminou; o município tem de ser da UF."})
	}
	agora := time.Now().In(fusoUF(p.cfg.UF)).Truncate(time.Second)
	ev := sefaz.EventoMDFe{Chave: p.doc.Chave, Tipo: "110112", Sequencia: 1, Data: agora, Protocolo: p.doc.Protocolo, DataEncerramento: agora, UFEncerramento: uf, MunEncerramento: mun}
	out, r, err := s.enviarEventoMDFe(ctx, p, ev, map[string]any{"uf": uf, "municipio_codigo": mun}, func(bg context.Context, tx pgx.Tx, r sefaz.RetornoMDFe) error {
		return atualizarAutorizadoMDFe(bg, tx, `UPDATE mdfe_documentos SET status='encerrado', protocolo_encerramento=$2, encerrado_em=now(), updated_at=now() WHERE id=$1 AND status='autorizado'`, id, r.Protocolo)
	})
	if err != nil {
		return out, err
	}
	if !sefaz.EventoMDFeRegistrado(r.CStat) {
		return out, apperr.InvalidMsg("A SEFAZ recusou o encerramento. " + textoCStatMDFe(r))
	}
	return out, nil
}

// CancelarMDFe cancela o manifesto autorizado (evento 110111) em até 24 h da autorização.
func (s *Service) CancelarMDFe(ctx context.Context, id uuid.UUID, justificativa string) (MDFeDocumento, error) {
	if err := perms.Require(ctx, "fiscal.mdfe.cancelar"); err != nil {
		return MDFeDocumento{}, err
	}
	just, err := contaTexto(justificativa, 15, 255, "justificativa", "A justificativa")
	if err != nil {
		return MDFeDocumento{}, err
	}
	p, err := s.prepararAcaoMDFe(ctx, id, "autorizado")
	if err != nil {
		return MDFeDocumento{}, err
	}
	if p.doc.PodeCancelarAte != nil && time.Now().After(*p.doc.PodeCancelarAte) {
		p.cli.Close()
		return MDFeDocumento{}, apperr.Conflict("O prazo de 24 horas para cancelar este MDF-e expirou. Encerre o manifesto.")
	}
	ev := sefaz.EventoMDFe{Chave: p.doc.Chave, Tipo: "110111", Sequencia: 1, Data: time.Now().In(fusoUF(p.cfg.UF)).Truncate(time.Second), Protocolo: p.doc.Protocolo, Justificativa: just}
	out, r, err := s.enviarEventoMDFe(ctx, p, ev, map[string]any{"justificativa": just}, func(bg context.Context, tx pgx.Tx, r sefaz.RetornoMDFe) error {
		return atualizarAutorizadoMDFe(bg, tx, `UPDATE mdfe_documentos SET status='cancelado', protocolo_cancelamento=$2, cancelado_em=now(), motivo=$3, updated_at=now() WHERE id=$1 AND status='autorizado'`, id, r.Protocolo, limpa(just, 300))
	})
	if err != nil {
		return out, err
	}
	if !sefaz.EventoMDFeRegistrado(r.CStat) {
		return out, apperr.InvalidMsg("A SEFAZ recusou o cancelamento. " + textoCStatMDFe(r))
	}
	return out, nil
}

// IncluirCondutorMDFe inclui um condutor no manifesto autorizado (evento 110114, até 99 por manifesto).
func (s *Service) IncluirCondutorMDFe(ctx context.Context, id uuid.UUID, in MDFeCondutorInput) (MDFeDocumento, error) {
	if err := perms.Require(perms.SemPlano(ctx), "fiscal.mdfe.emitir"); err != nil {
		return MDFeDocumento{}, err
	}
	nome, cpf := strings.TrimSpace(in.Nome), br.Digits(in.CPF)
	if in.FuncionarioID != nil && nome == "" {
		err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			var c string
			if e := tx.QueryRow(ctx, `SELECT nome, coalesce(cpf,'') FROM funcionarios WHERE id=$1 AND ativo`, *in.FuncionarioID).Scan(&nome, &c); e != nil {
				if e == pgx.ErrNoRows {
					return apperr.Invalid(map[string]string{"funcionario_id": "Funcionário não encontrado ou inativo."})
				}
				return e
			}
			cpf = br.Digits(c)
			return nil
		})
		if err != nil {
			return MDFeDocumento{}, err
		}
	}
	f := apperr.Fields{}
	if len(nome) < 2 {
		f.Add("nome", "Informe o nome do condutor.")
	}
	if !br.ValidCPF(cpf) {
		f.Add("cpf", "CPF do condutor inválido.")
	}
	if err := f.Err(); err != nil {
		return MDFeDocumento{}, err
	}
	p, err := s.prepararAcaoMDFe(ctx, id, "autorizado")
	if err != nil {
		return MDFeDocumento{}, err
	}
	for _, c := range p.doc.Condutores {
		if c.CPF == cpf {
			p.cli.Close()
			return MDFeDocumento{}, apperr.Conflict("Este condutor já está no MDF-e.")
		}
	}
	seq := 1
	for _, e := range p.doc.Eventos {
		if e.Tipo == "110114" && e.Aceito && e.Sequencia >= seq {
			seq = e.Sequencia + 1
		}
	}
	if seq > 99 {
		p.cli.Close()
		return MDFeDocumento{}, apperr.Conflict("O MDF-e já tem o máximo de inclusões de condutor.")
	}
	ev := sefaz.EventoMDFe{Chave: p.doc.Chave, Tipo: "110114", Sequencia: seq, Data: time.Now().In(fusoUF(p.cfg.UF)).Truncate(time.Second), CondutorNome: nome, CondutorCPF: cpf}
	out, r, err := s.enviarEventoMDFe(ctx, p, ev, map[string]any{"nome": nome, "cpf": cpf}, func(bg context.Context, tx pgx.Tx, r sefaz.RetornoMDFe) error {
		// relê sob trava: a lista de antes da SEFAZ pode ter mudado (outra inclusão), e só o manifesto autorizado recebe condutor
		var status string
		var atuais []byte
		if e := tx.QueryRow(bg, `SELECT status, condutores FROM mdfe_documentos WHERE id=$1 FOR UPDATE`, id).Scan(&status, &atuais); e != nil {
			return e
		}
		if status != "autorizado" {
			return apperr.Conflict("O MDF-e mudou de situação enquanto a ação era enviada. Consulte o MDF-e.")
		}
		var lista []MDFeCondutor
		if err := db.DecodificarJSON(atuais, &lista, "mdfe_documentos.condutores"); err != nil {
			return err
		}
		for _, c := range lista {
			if c.CPF == cpf {
				return apperr.Conflict("Este condutor já está no MDF-e.")
			}
		}
		b, _ := json.Marshal(append(lista, MDFeCondutor{Nome: nome, CPF: cpf}))
		_, e := tx.Exec(bg, `UPDATE mdfe_documentos SET condutores=$2, updated_at=now() WHERE id=$1`, id, b)
		return e
	})
	if err != nil {
		return out, err
	}
	if !sefaz.EventoMDFeRegistrado(r.CStat) {
		return out, apperr.InvalidMsg("A SEFAZ recusou a inclusão do condutor. " + textoCStatMDFe(r))
	}
	return out, nil
}

// XMLMDFe devolve o XML do manifesto: o autorizado (com o protocolo) ou, antes disso, o assinado.
func (s *Service) XMLMDFe(ctx context.Context, id uuid.UUID) (nome string, xml []byte, err error) {
	if err = perms.Require(ctx, "fiscal.mdfe.ver"); err != nil {
		return "", nil, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		d, e := s.lerMDFe(ctx, tx, id)
		if e != nil {
			return e
		}
		var proc, bruto string
		if e = tx.QueryRow(ctx, `SELECT coalesce(xml_proc,''), coalesce(xml,'') FROM mdfe_documentos WHERE id=$1`, id).Scan(&proc, &bruto); e != nil {
			return e
		}
		x := proc
		if x == "" {
			x = bruto
		}
		nome, xml = d.Chave+"-mdfe.xml", []byte(x)
		if nome == "-mdfe.xml" {
			nome = fmt.Sprintf("mdfe-%d.xml", d.Numero)
		}
		return nil
	})
	return
}
