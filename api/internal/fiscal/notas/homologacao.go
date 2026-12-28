package notas

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/perms"
)

// A marca atravessa os services normais e é conferida na última preparação do emissor.
// Mesmo se a configuração mudar entre passos, nenhum emissor de produção é criado.
type contextoHomologacao struct{}

const nomeDestHomologacao = "NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL"
const maxDuracaoHomologacao = 15 * time.Minute

var permissoesHomologacao = []string{"fiscal.notas.ver", "fiscal.notas.criar", "fiscal.notas.emitir", "fiscal.notas.cancelar", "fiscal.auxiliares.criar", "fiscal.compras.importar"}

// PermHomologacao é o que RodarHomologacao confere, na sintaxe do pedido do MCP («&» = todas).
func PermHomologacao() string { return strings.Join(permissoesHomologacao, "&") }

type ChecagemHomologacao struct {
	Pronto     bool               `json:"pronto"`
	Simulado   bool               `json:"simulado"`
	Pendencias []string           `json:"pendencias"`
	Servicos   []PassoHomologacao `json:"servicos"`
}

type PassoHomologacao struct {
	Nome      string     `json:"nome"`
	Status    string     `json:"status" enum:"aguardando,executando,concluido,erro"`
	CStat     *int       `json:"cstat"`
	Motivo    string     `json:"motivo"`
	Protocolo string     `json:"protocolo"`
	Hora      *time.Time `json:"hora"`
	NotaID    *uuid.UUID `json:"nota_id"`
	Modelo    int        `json:"modelo"`
	Numero    int64      `json:"numero"`
}

type RoteiroHomologacao struct {
	ID       uuid.UUID          `json:"id"`
	Status   string             `json:"status" enum:"executando,concluido,erro"`
	Simulado bool               `json:"simulado"`
	Inicio   time.Time          `json:"inicio"`
	Passos   []PassoHomologacao `json:"passos"`
}

type EstadoHomologacao struct {
	Ultimo *RoteiroHomologacao `json:"ultimo"`
}

func (s *Service) configHomologacao(ctx context.Context) (FiscalConfig, error) {
	var c FiscalConfig
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		c, e = lerConfig(ctx, tx, authctx.Atual(ctx).LojaID, true)
		return e
	})
	return c, err
}

func somenteHomologacao(c FiscalConfig) error {
	if c.NFe.Ambiente != 2 || c.NFCe.Ambiente != 2 {
		return apperr.Conflict("O roteiro só pode ser executado com NF-e e NFC-e em Homologação (tpAmb=2). A loja está em Produção.")
	}
	return nil
}

// ChecarHomologacao é a pré-checagem: não emite documento nem evento: apenas abre os segredos em memória
// e consulta o status 107 dos dois autorizadores. A abertura da tela não chama a rede.
// lojaID é a loja da tela que pediu (vazio: a da sessão): o certificado, o CSC e o cadastro conferidos são os dela.
func (s *Service) ChecarHomologacao(ctx context.Context, lojaID string) (ChecagemHomologacao, error) {
	if lojaID != "" {
		p := authctx.Atual(ctx)
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			loja, err := perms.LojaDoFiltro(ctx, tx, lojaID)
			if err != nil {
				return err
			}
			f := apperr.Fields{}
			if err := confere(ctx, tx, f, "loja_id", "lojas", loja); err != nil {
				return err
			}
			p.LojaID = loja
			return f.Err()
		}); err != nil {
			return ChecagemHomologacao{}, err
		}
		ctx = authctx.With(ctx, p)
	}
	return s.checarHomologacao(ctx, false)
}

// checarHomologacao faz a pré-checagem; somenteNFe dispensa as exigências da NFC-e (série, CSC e status do modelo 65),
// para homologar a NF-e de uma loja que ainda não gerou o CSC.
func (s *Service) checarHomologacao(ctx context.Context, somenteNFe bool) (ChecagemHomologacao, error) {
	out := ChecagemHomologacao{Simulado: s.configEmissao().Simulado, Pendencias: []string{}, Servicos: []PassoHomologacao{}}
	if e := perms.Require(ctx, "fiscal.notas.ver"); e != nil {
		return out, e
	}
	cfg, e := s.configHomologacao(ctx)
	if e != nil {
		return out, e
	}
	out.Pendencias = append(out.Pendencias, cfg.Pendencias...)
	add := func(ok bool, msg string) {
		if !ok {
			out.Pendencias = append(out.Pendencias, msg)
		}
	}
	add(somenteHomologacao(cfg) == nil, "Defina NF-e e NFC-e em Homologação (tpAmb=2).")
	add(cfg.UF == "BA", "Este roteiro é destinado a lojas da Bahia (UF BA).")
	add(!br.SoZeros(cfg.IE) && cfg.IE != "ISENTO" && reIE.MatchString(cfg.IE), "Informe a inscrição estadual da loja credenciada.")
	add(cfg.CRT >= 1 && cfg.CRT <= 3, "Informe o regime tributário (CRT 1, 2 ou 3).")
	add(cfg.NFe.Serie >= 0 && cfg.NFe.Serie <= 889, "Informe uma série normal de NF-e (0 a 889).")
	add(cfg.NFe.Ultimo <= 999999997, "Não há numeração livre suficiente nas séries da loja.")
	id, _ := strconv.Atoi(cfg.NFCe.tokenCSC(2))
	qrV3 := cfg.versaoQRDaLoja(2, s.configEmissao().NFCeQRVersaoTravada) == 3
	if !somenteNFe {
		add(cfg.NFCe.Serie >= 1 && cfg.NFCe.Serie <= 889, "Informe uma série de NFC-e (1 a 889).")
		add(cfg.NFCe.Ultimo < 999999999, "Não há numeração livre suficiente nas séries da loja.")
		add(qrV3 || (id > 0 && id <= 999999 && cfg.temCSC(2)), "Informe CSC e ID do token de homologação da NFC-e, ou use o QR Code versão 3 em Homologação.")
	}
	add(len(cfg.CodigoMunicipio) == 7 && strings.HasPrefix(cfg.CodigoMunicipio, "29"), "Informe o código IBGE de um município da Bahia (7 números).")
	cert := cfg.Certificado
	agora := time.Now()
	valido := cert != nil && !agora.Before(cert.ValidoDe) && agora.Before(cert.ValidoAte)
	add(valido, "Envie um certificado A1 dentro da validade.")
	raiz := br.Doc(cfg.CNPJ)
	add(cert != nil && len(raiz) == 14 && len(br.Doc(cert.Documento)) == 14 && raiz[:8] == br.Doc(cert.Documento)[:8], "O CNPJ do certificado A1 deve ter a mesma raiz do CNPJ da loja.")
	add(s.cofre != nil, "A chave de criptografia fiscal não está configurada no servidor.")
	for _, p := range permissoesHomologacao {
		add(authctx.Atual(ctx).Can(p), "Permissão necessária: "+p)
	}
	if len(out.Pendencias) > 0 {
		return out, nil
	}
	// Valida o material cifrado, inclusive em simulação; certificado inválido não é ocultado pelo simulado.
	e = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, e := s.CertificadoDaLoja(ctx, tx, cfg.LojaID); e != nil {
			return e
		}
		if qrV3 || somenteNFe {
			return nil
		}
		_, e := s.configNFCeV2(ctx, tx, cfg, 2)
		return e
	})
	if e != nil {
		out.Pendencias = append(out.Pendencias, "Não foi possível abrir o A1 ou o CSC armazenado. Envie os dados novamente.")
		return out, nil
	}
	ctx = context.WithValue(ctx, contextoHomologacao{}, true)
	modelos := []int{NFe, NFCe}
	if somenteNFe {
		modelos = modelos[:1]
	}
	for _, modelo := range modelos {
		r, e := s.statusHomologacao(ctx, modelo)
		if e == nil && r.CStat != 107 {
			e = apperr.Conflict(r.Mensagem())
		}
		p := passoRetorno("Status do serviço "+nomeModelo(modelo), modelo, r, e)
		out.Servicos = append(out.Servicos, p)
		if e != nil || r.CStat != 107 {
			out.Pendencias = append(out.Pendencias, p.Nome+": "+p.Motivo)
		}
	}
	out.Pronto = len(out.Pendencias) == 0
	return out, nil
}

func (s *Service) statusHomologacao(ctx context.Context, modelo int) (fiscal.Retorno, error) {
	var em fiscal.Emissor
	e := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, e := lerConfig(ctx, tx, authctx.Atual(ctx).LojaID, false)
		if e != nil {
			return e
		}
		if e = somenteHomologacao(c); e != nil {
			return e
		}
		em, e = s.emissorDaLoja(ctx, tx, c, modelo, 2)
		return e
	})
	if e != nil {
		return fiscal.Retorno{}, e
	}
	if c, ok := em.(interface{ Close() }); ok {
		defer c.Close()
	}
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	return em.StatusServico(cctx)
}

func passoRetorno(nome string, modelo int, r fiscal.Retorno, e error) PassoHomologacao {
	agora := time.Now()
	p := PassoHomologacao{Nome: nome, Modelo: modelo, Status: "concluido", Motivo: limpa(r.XMotivo, 500), Protocolo: r.Protocolo, Hora: &agora}
	if r.CStat != 0 {
		p.CStat = &r.CStat
	}
	if e != nil {
		p.Status = "erro"
		p.Motivo = limpa(e.Error(), 700)
	}
	return p
}

func (s *Service) ObterHomologacao(ctx context.Context) (EstadoHomologacao, error) {
	var out EstadoHomologacao
	if e := perms.Require(ctx, "fiscal.notas.ver"); e != nil {
		return out, e
	}
	e := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var b []byte
		var atualizado time.Time
		e := tx.QueryRow(ctx, `SELECT resultado,updated_at FROM fiscal_homologacoes WHERE loja_id=$1 ORDER BY created_at DESC, id DESC LIMIT 1`, authctx.Atual(ctx).LojaID).Scan(&b, &atualizado)
		if e == pgx.ErrNoRows {
			return nil
		}
		if e != nil {
			return e
		}
		if e = json.Unmarshal(b, &out.Ultimo); e != nil {
			return e
		}
		// Projeção de leitura: o próximo POST arquiva a reserva expirada.
		if out.Ultimo.Status == "executando" && time.Since(atualizado) > 30*time.Minute {
			out.Ultimo.Status = "erro"
			for i := range out.Ultimo.Passos {
				if out.Ultimo.Passos[i].Status == "executando" {
					out.Ultimo.Passos[i].Status = "erro"
					out.Ultimo.Passos[i].Motivo = "Execução interrompida, sem progresso há 30 minutos. Confira as notas e os eventos antes de repetir."
				}
			}
		}
		return nil
	})
	return out, e
}

func (s *Service) salvarHomologacao(ctx context.Context, r RoteiroHomologacao) error {
	// Persiste mesmo se o cliente fechar a tela. Sem certificado/senha/CSC no resultado.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	b, e := json.Marshal(r)
	if e != nil {
		return e
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `UPDATE fiscal_homologacoes SET status=$2,resultado=$3,updated_at=now() WHERE id=$1`, r.ID, r.Status, b)
		return e
	})
}

type RodarHomologacaoInput struct {
	CNPJDestinatario string `json:"cnpj_destinatario,omitempty" doc:"CNPJ cadastrado e ativo de destinatário de ensaio, não contribuinte de ICMS na UF da loja. Sem CNPJ ou CPF informado, usa 12ABC34501DE35." jsonschema:"CNPJ opcional de destinatário de ensaio cadastrado, ativo e não contribuinte de ICMS na UF da loja."`
	CPFDestinatario  string `json:"cpf_destinatario,omitempty" doc:"CPF opcional do destinatário de ensaio, exclusivo com cnpj_destinatario. Use CPF próprio ou autorizado." jsonschema:"CPF opcional do destinatário de ensaio, exclusivo com cnpj_destinatario."`
	SomenteNFe       bool   `json:"somente_nfe,omitempty" doc:"Executa apenas as etapas da NF-e (55) e a distribuição, sem NFC-e nem CSC. Para lojas que ainda não geraram o CSC de homologação." jsonschema:"Se verdadeiro, pula a NFC-e (status, emissão e cancelamento) e não exige CSC."`
}

const (
	passoStatusNFe    = "Status do serviço NF-e"
	passoStatusNFCe   = "Status do serviço NFC-e"
	passoEmitirNFe    = "Emitir NF-e de teste"
	passoConsultarNFe = "Consultar protocolo NF-e"
	passoCCe          = "Carta de correção NF-e"
	passoCancelarNFe  = "Cancelar NF-e"
	passoEmitirNFCe   = "Emitir NFC-e de teste"
	passoCancelarNFCe = "Cancelar NFC-e"
	passoDistribuicao = "Consultar distribuição DF-e"
)

func passosHomologacao(somenteNFe bool) []string {
	if somenteNFe {
		return []string{passoStatusNFe, passoEmitirNFe, passoConsultarNFe, passoCCe, passoCancelarNFe, passoDistribuicao}
	}
	return []string{passoStatusNFe, passoStatusNFCe, passoEmitirNFe, passoConsultarNFe, passoCCe, passoCancelarNFe, passoEmitirNFCe, passoCancelarNFCe, passoDistribuicao}
}

// RodarHomologacao usa exclusivamente os services das telas. Cada execução guarda
// seu histórico; uma repetição consome novos números normais, sem resetar contador.
func (s *Service) RodarHomologacao(ctx context.Context, in RodarHomologacaoInput) (RoteiroHomologacao, error) {
	var out RoteiroHomologacao
	for _, p := range permissoesHomologacao {
		if e := perms.Require(ctx, p); e != nil {
			return out, e
		}
	}
	cfg, e := s.configHomologacao(ctx)
	if e != nil {
		return out, e
	}
	if e = somenteHomologacao(cfg); e != nil {
		return out, e
	}
	cnpj, cpf := strings.TrimSpace(in.CNPJDestinatario), strings.TrimSpace(in.CPFDestinatario)
	documento := "12ABC34501DE35"
	switch {
	case cnpj != "" && cpf != "":
		return out, apperr.InvalidMsg("Informe apenas um documento para o destinatário de ensaio: CNPJ ou CPF.")
	case cnpj != "":
		if !br.ValidCNPJ(cnpj) {
			return out, apperr.InvalidMsg("Informe um CNPJ válido para o destinatário de ensaio.")
		}
		documento = br.Doc(cnpj)
	case cpf != "":
		if len(br.Doc(cpf)) != 11 || !br.ValidCPF(cpf) {
			return out, apperr.InvalidMsg("Informe um CPF válido para o destinatário de ensaio.")
		}
		documento = br.Doc(cpf)
	}
	checagem, e := s.checarHomologacao(ctx, in.SomenteNFe)
	if e != nil {
		return out, e
	}
	if !checagem.Pronto {
		return out, apperr.InvalidMsg("Pré-checagem: " + strings.Join(checagem.Pendencias, "; "))
	}
	ctx, cancel := context.WithTimeout(context.WithValue(context.WithoutCancel(ctx), contextoHomologacao{}, true), maxDuracaoHomologacao)
	defer cancel()
	out = RoteiroHomologacao{ID: novoID(), Status: "executando", Simulado: s.configEmissao().Simulado, Inicio: time.Now(), Passos: []PassoHomologacao{}}
	for _, nome := range passosHomologacao(in.SomenteNFe) {
		out.Passos = append(out.Passos, PassoHomologacao{Nome: nome, Status: "aguardando"})
	}
	e = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// A reserva não fica aberta durante a rede; serializa só a criação de execuções.
		if _, e := tx.Exec(ctx, `SELECT 1 FROM fiscal_lojas WHERE loja_id=$1 FOR UPDATE`, cfg.LojaID); e != nil {
			return e
		}
		// Uma queda do processo não repete envios incertos automaticamente. Depois
		// de 30 min sem progresso, libera uma NOVA execução com novos números.
		if _, e := tx.Exec(ctx, `UPDATE fiscal_homologacoes SET status='erro', resultado=jsonb_set(resultado,'{status}','"erro"'::jsonb),updated_at=now() WHERE loja_id=$1 AND status='executando' AND updated_at < now()-interval '30 minutes'`, cfg.LojaID); e != nil {
			return e
		}
		c, e := lerConfig(ctx, tx, cfg.LojaID, false)
		if e != nil {
			return e
		}
		if e = somenteHomologacao(c); e != nil {
			return e
		}
		var ocupado bool
		if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM fiscal_homologacoes WHERE loja_id=$1 AND status='executando')`, cfg.LojaID).Scan(&ocupado); e != nil {
			return e
		}
		if ocupado {
			return apperr.Conflict("Já há um roteiro em execução ou interrompido nesta loja. Confira os passos antes de repetir.")
		}
		b, _ := json.Marshal(out)
		_, e = tx.Exec(ctx, `INSERT INTO fiscal_homologacoes(id,tenant_id,loja_id,status,resultado) VALUES($1,app_tenant(),$2,'executando',$3)`, out.ID, cfg.LojaID, b)
		return e
	})
	if e != nil {
		return out, e
	}
	var nf, nfc NotaFiscal
	var natureza uuid.UUID
	for i := range out.Passos {
		if err := ctx.Err(); err != nil {
			out.Status = "erro"
			out.Passos[i] = passoRetorno(out.Passos[i].Nome, 0, fiscal.Retorno{}, err)
			return out, s.salvarHomologacao(ctx, out)
		}
		out.Passos[i].Status = "executando"
		if e = s.salvarHomologacao(ctx, out); e != nil {
			return out, e
		}
		p := out.Passos[i]
		var r fiscal.Retorno
		var err error
		nota := func(n NotaFiscal) {
			p.NotaID = &n.ID
			p.Numero = n.Numero
			p.Modelo = n.Modelo
			r = fiscal.Retorno{XMotivo: n.Motivo, Protocolo: n.Protocolo}
			if n.CStat != nil {
				r.CStat = *n.CStat
			}
		}
		switch p.Nome {
		case passoStatusNFe, passoStatusNFCe:
			p.Modelo = NFe
			if p.Nome == passoStatusNFCe {
				p.Modelo = NFCe
			}
			r, err = s.statusHomologacao(ctx, p.Modelo)
			if err == nil && r.CStat != 107 {
				err = apperr.Conflict(r.Mensagem())
			}
		case passoEmitirNFe, passoEmitirNFCe:
			modelo := NFe
			if p.Nome == passoEmitirNFCe {
				modelo = NFCe
			}
			if natureza == uuid.Nil {
				natureza, err = s.prepararCadastroHomologacao(ctx, cfg)
			}
			var n NotaFiscal
			if err == nil {
				n, err = s.Criar(ctx, modelo, entradaHomologacao(cfg, natureza, out.ID, documento))
			}
			if err == nil {
				// Guarda o id antes de transmitir: resposta perdida continua rastreável.
				nota(n)
				out.Passos[i] = p
				err = s.salvarHomologacao(ctx, out)
				if err == nil {
					n, err = s.Emitir(ctx, modelo, n.ID)
				}
				if n.ID != uuid.Nil {
					nota(n)
				}
				if modelo == NFe {
					nf = n
				} else {
					nfc = n
				}
				if err == nil && n.Status != "autorizada" {
					err = apperr.Conflict(n.Motivo)
				}
			}
		case passoConsultarNFe:
			var q ConsultaNota
			q, err = consultarAposAutorizacao(ctx, nf.Status == "autorizada", esperasConsultaHomologacao, func() (ConsultaNota, error) {
				return s.Consultar(ctx, NFe, nf.ID)
			})
			nota(nf)
			r = fiscal.Retorno{CStat: q.CStat, XMotivo: q.Motivo, Protocolo: q.Protocolo}
			if err == nil && (!fiscal.CStatAutorizado(q.CStat) || q.Protocolo == "") {
				err = apperr.Conflict(q.Motivo)
			}
		case passoCCe:
			var ev EventoNota
			ev, err = s.CartaCorrecao(ctx, nf.ID, "Roteiro de homologacao: corrigir informacao complementar para teste de comunicacao, sem alterar valores ou tributos.")
			nota(nf)
			r = fiscal.Retorno{XMotivo: ev.Motivo, Protocolo: ev.Protocolo}
			if ev.CStat != nil {
				r.CStat = *ev.CStat
			}
		case passoCancelarNFe, passoCancelarNFCe:
			n := nf
			if p.Nome == passoCancelarNFCe {
				n = nfc
			}
			nota(n)
			id := n.ID
			n, err = s.Cancelar(ctx, n.Modelo, n.ID, "Cancelamento de documento de teste do roteiro automatico de homologacao.")
			// A nota conserva cStat/protocolo da autorização. O resultado deste
			// passo vem do evento de cancelamento que o service acabou de gravar.
			r = fiscal.Retorno{}
			evErr := s.db.Tx(ctx, func(tx pgx.Tx) error {
				evs, e := listarEventos(ctx, tx, "e.nota_id=$1 AND e.tipo='cancelamento'", id)
				if e != nil {
					return e
				}
				if len(evs) > 0 {
					ev := evs[0]
					r.XMotivo, r.Protocolo = ev.Motivo, ev.Protocolo
					if ev.CStat != nil {
						r.CStat = *ev.CStat
					}
				}
				return nil
			})
			if err == nil {
				err = evErr
			}
		case passoDistribuicao:
			var d ResultadoDistribuicao
			d, err = s.ConsultarComprasSEFAZ(ctx)
			r = fiscal.Retorno{CStat: d.CStat, XMotivo: d.Mensagem}
		}
		fin := passoRetorno(p.Nome, p.Modelo, r, err)
		fin.NotaID, fin.Numero = p.NotaID, p.Numero
		out.Passos[i] = fin
		if err != nil {
			out.Status = "erro"
		} else if i == len(out.Passos)-1 {
			out.Status = "concluido"
		}
		if e = s.salvarHomologacao(ctx, out); e != nil {
			return out, e
		}
		if err != nil {
			return out, nil
		} // resultado fiscal do roteiro, legível também via GET
	}
	return out, nil
}

// A SEFAZ-BA autoriza num sistema e responde a consulta em outro: na homologação de
// 27/11/2026 (X-08), a consulta da NF-e recém-autorizada deu 217 por cerca de 80 s e
// depois 100 com o mesmo protocolo. Só a nota já autorizada espera; 217 de nota não
// autorizada é resultado definitivo.
var esperasConsultaHomologacao = []time.Duration{15 * time.Second, 15 * time.Second, 30 * time.Second, 30 * time.Second, 60 * time.Second, 60 * time.Second}

func consultarAposAutorizacao(ctx context.Context, autorizada bool, esperas []time.Duration, consultar func() (ConsultaNota, error)) (ConsultaNota, error) {
	q, err := consultar()
	for _, pausa := range esperas {
		if err != nil || !autorizada || q.CStat != 217 {
			break
		}
		if err := espera.Dormir(ctx, pausa); err != nil {
			return q, err
		}
		q, err = consultar()
	}
	return q, err
}

func (s *Service) prepararCadastroHomologacao(ctx context.Context, c FiscalConfig) (uuid.UUID, error) {
	// Cadastros exclusivos do ensaio, sem alterar as regras e os padrões do contador.
	sit := "102"
	aliq := "0"
	pis := "49"
	aliqPis := "0"
	aliqCofins := "0"
	if c.CRT != 1 {
		sit = "00"
		aliq = "20.5"
		pis = "01"
		aliqPis = "1.65"
		aliqCofins = "7.6"
	}
	nome := fmt.Sprintf("Homologação automática CRT %d · %s", c.CRT, c.LojaID)
	var existente uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, `SELECT id FROM fiscal_naturezas WHERE nome=$1 AND somente_homologacao AND $2=ANY(lojas)`, nome, c.LojaID).Scan(&existente)
		if e == pgx.ErrNoRows {
			return nil
		}
		return e
	})
	if err != nil || existente != uuid.Nil {
		return existente, err
	}
	// Se houve queda depois de criar só o grupo, reaproveita-o também.
	var grupoID uuid.UUID
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, `SELECT id FROM fiscal_grupos WHERE nome=$1 AND somente_homologacao`, nome).Scan(&grupoID)
		if e == pgx.ErrNoRows {
			return nil
		}
		return e
	})
	if err != nil {
		return uuid.Nil, err
	}
	if grupoID == uuid.Nil {
		g, e := s.SalvarGrupo(ctx, uuid.Nil, GrupoTributacaoInput{Nome: nome, Regras: []RegraTributacao{{UFs: []string{}, ICMS: RegraICMS{Situacao: sit, Aliquota: aliq}, PIS: RegraPISCOFINS{Situacao: pis, Aliquota: aliqPis}, COFINS: RegraPISCOFINS{Situacao: pis, Aliquota: aliqCofins}}}})
		if e != nil {
			return uuid.Nil, e
		}
		grupoID = g.ID
	}
	n, e := s.SalvarNatureza(ctx, uuid.Nil, NaturezaOperacaoInput{Nome: nome, Tipo: "saida", Finalidade: 1, ConsumidorFinal: true, Atendimento: 1, GrupoID: grupoID, CFOPInterno: "5102", CFOPInterestadual: "6108", Lojas: []uuid.UUID{c.LojaID}})
	return n.ID, e
}

func entradaHomologacao(c FiscalConfig, natureza, run uuid.UUID, documento string) NotaInput {
	info := fmt.Sprintf("TESTE DO ROTEIRO DE HOMOLOGACAO %s - SEM VALOR FISCAL. Nao movimentar estoque ou financeiro.", run)
	return NotaInput{LojaID: &c.LojaID, NaturezaID: natureza, InfoComplementar: &info,
		Destinatario: &NotaDestinatario{Documento: documento, Nome: nomeDestHomologacao, IndicadorIE: 9, CEP: c.CEP, Logradouro: c.Logradouro, Numero: c.Numero, Bairro: c.Bairro, Cidade: c.Cidade, CodigoMunicipio: c.CodigoMunicipio, UF: c.UF},
		Itens:        []NotaItemInput{{Codigo: "HOMOLOGACAO", Descricao: "TESTE DE HOMOLOGACAO - SEM VALOR FISCAL", NCM: "61091000", CFOP: "5102", Unidade: "UN", Quantidade: "1", ValorUnit: "1.00"}}, Pagamentos: []NotaPagamento{{Meio: "01", Valor: "1.00"}}, Transporte: &NotaTransporte{Modalidade: 9}}
}
