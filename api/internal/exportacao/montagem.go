package exportacao

import (
	"archive/zip"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"nitrous/api/internal/platform/storage"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/planilha"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// limitado escreve no arquivo temporário e recusa passar do teto: o ZIP nunca enche o disco sem limite.
type limitado struct {
	w      io.Writer
	n, max int64
}

func (l *limitado) Write(p []byte) (int, error) {
	if l.n+int64(len(p)) > l.max {
		return 0, apperr.InvalidMsg(fmt.Sprintf("Os dados da empresa passam do limite de %d GB de uma exportação. Fale com o suporte.", l.max>>30))
	}
	n, err := l.w.Write(p)
	l.n += int64(n)
	return n, err
}

func quem(ctx context.Context) authctx.Principal {
	p, _ := authctx.From(ctx)
	return p
}

// executar monta o ZIP e avisa. Roda em segundo plano, com a sessão de quem pediu (a mesma permissão das telas de exportação).
func (s *Service) executar(ctx context.Context, id uuid.UUID) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("exportação da empresa: pânico", "id", id, "erro", r)
			s.falhar(ctx, id, errors.New("erro inesperado ao montar a exportação"))
		}
	}()
	s.vagas <- struct{}{} // uma montagem por vez: as outras ficam «na fila» (iniciado_em vazio)
	defer func() { <-s.vagas }()
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE exportacoes_empresa SET iniciado_em = now(), updated_at = now() WHERE id = $1 AND status = 'gerando'`, id)
		return err
	}); err != nil {
		s.falhar(ctx, id, err)
		return
	}
	if err := s.montarEGuardar(ctx, id); err != nil {
		slog.Warn("exportação da empresa: falhou", "id", id, "erro", err)
		s.falhar(ctx, id, err)
		return
	}
	s.avisarPronta(ctx, id)
}

func (s *Service) progresso(ctx context.Context, id uuid.UUID, feitos int) {
	//tx:ok o progresso é só indicativo: a próxima atualização ou o fim da exportação o corrigem
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE exportacoes_empresa SET progresso = $2, updated_at = now() WHERE id = $1 AND status = 'gerando'`, id, feitos)
		return err
	})
}

func limitar(s string, n int) string { return texto.Reticencias(strings.TrimSpace(s), n) }

func msgDe(err error) string {
	if ae, ok := apperr.As(err); ok {
		return limitar(ae.Msg, 300)
	}
	return limitar(err.Error(), 300)
}

// falhar grava a falha e avisa quem pediu.
func (s *Service) falhar(ctx context.Context, id uuid.UUID, causa error) {
	msg := msgDe(causa)
	var chave string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// o ZIP que chegou a ser guardado antes da falha não fica órfão no armazenamento
		return tx.QueryRow(ctx, `UPDATE exportacoes_empresa e SET status = 'falhou', erro = $2, arquivo = '', updated_at = now()
			FROM (SELECT id, arquivo FROM exportacoes_empresa WHERE id = $1) v WHERE e.id = v.id RETURNING v.arquivo`, id, msg).Scan(&chave)
	})
	if err != nil {
		slog.Error("exportação da empresa: gravar a falha", "id", id, "erro", err)
		return
	}
	storage.Remover(ctx, s.st, chave, "exportacao-empresa-falha")
	s.publicar(ctx, id, eventos.ExportacaoEmpresaFalhou, "Exportação dos dados da empresa", msg)
}

// publicar põe o aviso no sino de quem pediu.
func (s *Service) publicar(ctx context.Context, id uuid.UUID, tipo, titulo, detalhe string) {
	carga := map[string]any{"id": id, "titulo": titulo, "detalhe": detalhe, "user_id": quem(ctx).UserID}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error { return eventos.Publicar(ctx, tx, tipo, id, carga) }); err != nil {
		slog.Error("exportação da empresa: publicar o aviso", "id", id, "erro", err)
	}
}

// montarEGuardar lê tudo sob RLS (só a empresa de quem pediu), monta o ZIP num arquivo temporário e o guarda, sem juntá-lo na memória.
func (s *Service) montarEGuardar(ctx context.Context, id uuid.UUID) error {
	if err := s.garantirPasta(); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.tmpDir, "exportacao-empresa-*.zip")
	if err != nil {
		return err
	}
	defer func() { tmp.Close(); os.Remove(tmp.Name()) }()
	lim := &limitado{w: tmp, max: s.limite}
	zw := zip.NewWriter(lim)
	var gravados []arquivoGravado
	feitos := 0
	registrar := func(a arquivoGravado) {
		gravados = append(gravados, a)
		feitos++
		s.progresso(ctx, id, feitos)
	}

	// Cadastros e itens: as mesmas colunas das exportações das telas, sem o teto de páginas.
	for _, papel := range cadastros.Papeis {
		b, err := s.cad.ExportarCSVCompleto(ctx, papel)
		if err != nil {
			return err
		}
		a, err := s.copiarCSV(zw, "cadastros/"+papel.Plural()+".csv", "Cadastro de "+strings.ToLower(papel.Plural())+" (ativos e inativos), com as mesmas colunas da exportação da tela.", b)
		if err != nil {
			return err
		}
		registrar(a)
	}
	for _, tipo := range []itens.Tipo{itens.Produto, itens.Servico} {
		b, err := s.itens.ExportarCSVCompleto(ctx, tipo)
		if err != nil {
			return err
		}
		nome := map[itens.Tipo]string{itens.Produto: "produtos", itens.Servico: "servicos"}[tipo]
		a, err := s.copiarCSV(zw, "itens/"+nome+".csv", "Cadastro de "+nome+" (ativos e inativos), com as mesmas colunas da exportação da tela.", b)
		if err != nil {
			return err
		}
		registrar(a)
	}
	// Pedidos, financeiro, estoque e os contatos dos cadastros: direto do banco.
	for _, e := range s.entidades {
		a, err := s.escrever(ctx, zw, e)
		if err != nil {
			return err
		}
		registrar(a)
	}
	// Notas: os XML de produção de todas as lojas e todos os períodos, e o índice (o mesmo resumo do pacote do contador).
	h, indice, err := pacote.MontarHistorico(ctx, func(fn func(pgx.Tx) error) error { return s.db.Tx(ctx, fn) }, zw, "notas/", nil)
	if err != nil {
		return err
	}
	a, err := s.copiarCSV(zw, "notas/indice-notas.csv", fmt.Sprintf("Índice das notas fiscais de produção (NF-e, NFC-e, NFS-e emitidas e NF-e recebidas) e dos eventos: %d XML de notas e %d de eventos, nas pastas deste diretório. Notas em homologação, simuladas ou ainda em rascunho não têm valor fiscal e ficam de fora.", h.QtdXML, h.QtdEventos), indice,
		map[string]string{"Tipo": "Tipo do documento: NF-e, NFC-e, NFS-e, NF-e recebida ou evento (cancelamento, carta de correção, inutilização).", "Valor": "Valor da nota, em reais (vazio nos eventos)."})
	if err != nil {
		return err
	}
	registrar(a)
	// Anexos.
	a, err = s.anexos(ctx, zw)
	if err != nil {
		return err
	}
	registrar(a)
	// Dados brutos: toda tabela da empresa (menos segredos, sessões e caches, que o índice lista com o motivo).
	if err := s.exportarBrutas(ctx, zw, registrar); err != nil {
		return err
	}

	// LEIAME por último: só ele sabe o que saiu de verdade.
	var empresa string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT nome FROM tenants WHERE id = app_tenant()`).Scan(&empresa)
	}); err != nil {
		return err
	}
	leiame := montarLeiame(empresa, s.agora(), gravados)
	w, err := s.novoArquivo(zw, "LEIAME.txt")
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, leiame); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	impressao, _, err := token.HashHexLeitor(tmp) // a impressão do ZIP, para quem baixa conferir (platform/token é o único SHA-256 do produto)
	if err != nil {
		return err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	tenant := quem(ctx).TenantID
	chave := "exportacoes-empresa/" + tenant.String() + "/" + id.String() + ".zip"
	// A chave vai para a linha antes de o arquivo ser gravado: se a API morrer no meio, a limpeza sabe o que apagar.
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE exportacoes_empresa SET arquivo = $2, bytes = $3 WHERE id = $1`, id, chave, lim.n)
		return err
	}); err != nil {
		return err
	}
	if err := s.guardar(ctx, chave, tmp); err != nil {
		return fmt.Errorf("guardar o ZIP: %w", err)
	}
	nome := "nitrous-dados-" + slug(empresa) + "-" + s.agora().In(brt).Format("2006-01-02") + ".zip"
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE exportacoes_empresa SET status = 'pronta', progresso = $2, qtd_arquivos = $3, bytes = $4, sha256 = $5, nome_arquivo = $6, arquivo = $7,
			expira_em = $8, updated_at = now() WHERE id = $1`, id, feitos, len(gravados)+1, lim.n, impressao, nome, chave, s.agora().Add(Validade))
		return err
	})
	if err != nil {
		storage.Remover(ctx, s.st, chave, "exportacao-empresa-gravar")
	}
	return err
}

var (
	naoSeguro     = regexp.MustCompile(`[^a-z0-9]+`)
	naoSeguroNome = regexp.MustCompile(`[^\p{L}\p{N}._-]+`)
)

// nomeSeguro deixa o nome do anexo valer como nome de arquivo no ZIP (sem barras nem caracteres de controle).
func nomeSeguro(n string) string {
	n = strings.Trim(naoSeguroNome.ReplaceAllString(n, "_"), "._")
	if n == "" {
		return "arquivo"
	}
	return limitar(n, 120)
}

func slug(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ç", "c").Replace(s)
	s = strings.Trim(naoSeguro.ReplaceAllString(s, "-"), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	if s == "" {
		return "empresa"
	}
	return s
}

// copiarCSV grava no ZIP um CSV que já veio pronto (das exportações de cadastros e itens, ou do índice das notas) e lê o cabeçalho e o
// número de linhas dele para o LEIAME.
func (s *Service) copiarCSV(zw *zip.Writer, caminho, desc string, b []byte, descCol ...map[string]string) (arquivoGravado, error) {
	w, err := s.novoArquivo(zw, caminho)
	if err != nil {
		return arquivoGravado{}, err
	}
	if _, err := w.Write(b); err != nil {
		return arquivoGravado{}, err
	}
	r := csv.NewReader(strings.NewReader(texto.SemBOM(string(b))))
	r.Comma, r.FieldsPerRecord, r.LazyQuotes = ';', -1, true
	regs, err := r.ReadAll()
	if err != nil {
		return arquivoGravado{}, err
	}
	a := arquivoGravado{caminho: caminho, desc: desc}
	if len(descCol) > 0 {
		a.descCol = descCol[0]
	}
	if len(regs) > 0 {
		a.colunas, a.linhas = regs[0], len(regs)-1
	}
	return a, nil
}

// anexos copia os arquivos anexados (cadastros, itens, pedidos…) para o ZIP e grava o índice deles.
func (s *Service) anexos(ctx context.Context, zw *zip.Writer) (arquivoGravado, error) {
	type anexo struct {
		id, eid        uuid.UUID
		entidade, nome string
		mime, chave    string
		tamanho        int64
		criado         time.Time
	}
	var lista []anexo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, entidade, entidade_id, nome, mime, tamanho, storage_key, created_at FROM anexos ORDER BY created_at, id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a anexo
			if err := rows.Scan(&a.id, &a.entidade, &a.eid, &a.nome, &a.mime, &a.tamanho, &a.chave, &a.criado); err != nil {
				return err
			}
			lista = append(lista, a)
		}
		return rows.Err()
	})
	if err != nil {
		return arquivoGravado{}, err
	}
	cab := []string{"ID", "Entidade", "ID da entidade", "Nome do arquivo", "Tipo", "Tamanho (bytes)", "Enviado em", "Arquivo no ZIP"}
	out := arquivoGravado{caminho: "anexos/anexos.csv", colunas: cab, descCol: map[string]string{
		"ID": "Identificador do anexo.", "Entidade": "A que o anexo pertence (pessoa, item, pedido…).", "ID da entidade": "Identificador do cadastro ou documento dono do anexo.",
		"Nome do arquivo": "Nome original do arquivo.", "Tipo": "Tipo do arquivo (MIME).", "Tamanho (bytes)": "Tamanho informado no envio.", "Enviado em": "Quando foi anexado.",
		"Arquivo no ZIP": "Caminho do arquivo dentro deste ZIP; «não encontrado no armazenamento» quando o arquivo se perdeu.",
	}}
	var buf strings.Builder
	idx := planilha.NovoCSV(&buf)
	_ = idx.Linha(cab)
	tenant := quem(ctx).TenantID.String() + "/"
	for _, a := range lista {
		caminho := "anexos/" + a.entidade + "/" + a.eid.String() + "/" + a.id.String() + "-" + nomeSeguro(a.nome)
		ok := strings.HasPrefix(a.chave, tenant) // a chave de outra empresa nunca é lida
		if ok {
			if r, err := s.abrir(ctx, a.chave); err == nil {
				w, e := s.novoArquivoComo(zw, caminho, metodoPara(a.mime, a.nome))
				if e == nil {
					_, e = io.Copy(w, r)
				}
				r.Close()
				if e != nil {
					return out, e
				}
			} else {
				ok = false
			}
		}
		if !ok {
			caminho = "não encontrado no armazenamento"
		}
		_ = idx.Linha([]string{a.id.String(), a.entidade, a.eid.String(), a.nome, a.mime, fmt.Sprint(a.tamanho), a.criado.In(brt).Format("02/01/2006 15:04"), caminho})
		out.linhas++
	}
	_ = idx.Fechar()
	out.desc = fmt.Sprintf("Anexos (fotos, documentos e arquivos enviados) em pastas por assunto; este índice liga cada arquivo ao cadastro ou documento dono. %d arquivo(s).", len(lista))
	w, err := s.novoArquivo(zw, out.caminho)
	if err != nil {
		return out, err
	}
	_, err = io.WriteString(w, buf.String())
	return out, err
}
