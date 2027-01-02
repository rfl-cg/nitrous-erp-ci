// Comando ponte-t3: PROVA TÉCNICA (lote 73-T3P). Um programa no computador busca ordens numa fila, confere o código do
// autenticador, entrega a uma conversa do T3 e devolve a resposta, sem abrir porta para fora. Não cria tarefa agendada nem muda
// configuração do T3. Como usar e o roteiro do ensaio: docs/modulos/orquestrador-ponte.md.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/totp"
)

const uso = `ponte-t3: prova técnica das ordens do console para o T3

  ponte-t3 cadastrar   [--pasta P] [--substituir]      cria o código do autenticador
  ponte-t3 desbloquear [--pasta P]                     libera a ponte bloqueada por código errado
  ponte-t3 fila-falsa  [--porta 8790]                  fila local com três mensagens de exemplo
  ponte-t3 ferramentas [--pasta P]                     lista os nomes das ferramentas que o token enxerga (só consulta)
  ponte-t3 rodar       --fila URL --conversa ID [--pasta P] [--uma-vez]

O endereço e o token do T3 são lidos dos arquivos «endereco-t3» e «token-t3» da pasta (permissão 0600), nunca da linha de comando.
`

func main() {
	ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt)
	defer parar()
	if err := executar(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "ponte-t3:", err)
		os.Exit(1)
	}
}

func executar(ctx context.Context, args []string, entrada io.Reader, saida io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(saida, uso)
		return nil
	}
	fl := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fl.SetOutput(saida)
	padrao := ""
	if dir, err := os.UserConfigDir(); err == nil {
		padrao = filepath.Join(dir, "nitrous-ponte")
	}
	pasta := fl.String("pasta", padrao, "pasta local da ponte")
	substituir := fl.Bool("substituir", false, "troca o código já cadastrado")
	porta := fl.Int("porta", 8790, "porta da fila falsa em 127.0.0.1")
	fila := fl.String("fila", "", "endereço da fila")
	conversa := fl.String("conversa", "", "id da conversa de destino")
	umaVez := fl.Bool("uma-vez", false, "uma passagem só")
	if err := fl.Parse(args[1:]); err != nil {
		return err
	}
	if *pasta == "" {
		return errors.New("informe --pasta")
	}
	cofre := Cofre{Pasta: *pasta}
	if args[0] == "cadastrar" || args[0] == "desbloquear" || args[0] == "rodar" {
		// uma só ponte por vez mexe no arquivo de estado
		if err := os.MkdirAll(*pasta, 0o700); err != nil {
			return err
		}
		soltar, err := travar(*pasta)
		if err != nil {
			return err
		}
		defer soltar()
	}

	switch args[0] {
	case "cadastrar":
		segredo, err := cofre.Cadastrar(*substituir)
		if err != nil {
			return err
		}
		fmt.Fprintf(saida, "Cadastre no autenticador «Nitrous Orquestrador». Estes dados aparecem só agora.\n\nChave: %s\n%s\n",
			totp.Formatar(segredo), totp.URI("Nitrous Orquestrador", "computador", segredo))
		return nil
	case "desbloquear":
		e, err := cofre.Carregar()
		if err != nil {
			return err
		}
		e.Erros, e.Bloqueada = 0, false
		return cofre.Salvar(e)
	case "fila-falsa":
		return servirFalsa(ctx, *porta, entrada, saida)
	case "ferramentas", "rodar":
	default:
		fmt.Fprint(saida, uso)
		return fmt.Errorf("comando desconhecido: %s", args[0])
	}

	token, err := cofre.ler(arquivoToken)
	if err != nil {
		return err
	}
	t3, err := cofre.ler(arquivoEndereco)
	if err != nil {
		return err
	}
	if args[0] == "ferramentas" {
		s, err := conectarT3(ctx, t3, token)
		if err != nil {
			return err
		}
		defer s.Close()
		for f, err := range s.Tools(ctx, nil) {
			if err != nil {
				return errT3
			}
			fmt.Fprintln(saida, f.Name)
		}
		return nil
	}

	if strings.TrimSpace(*conversa) == "" {
		return errors.New("informe --conversa")
	}
	if _, err := conferirEndereco(t3); err != nil {
		return err
	}
	cliente, err := NovaFila(*fila)
	if err != nil {
		return err
	}
	p := &Ponte{Fila: cliente, Cofre: cofre, Conectar: ConectarConversa(t3, token, *conversa),
		Registro: saida, Agora: time.Now, Espera: 10 * time.Minute, Intervalo: 2 * time.Second, Ocultar: []string{token}}
	if *umaVez {
		return p.Rodar(ctx)
	}
	return p.Servir(ctx, 10*time.Second)
}

// servirFalsa abre a fila de exemplo e pede no terminal o código de cada mensagem.
func servirFalsa(ctx context.Context, porta int, entrada io.Reader, saida io.Writer) error {
	f := NovaFilaFalsa()
	f.Aviso = saida
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", porta))
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: f.Handler(), ReadHeaderTimeout: 5 * time.Second}
	defer srv.Close()
	erro := make(chan error, 1)
	jobs.Go(ctx, "ponte-t3: fila falsa", func() { erro <- srv.Serve(l) })
	fmt.Fprintf(saida, "Fila de exemplo em http://%s\n", l.Addr())
	leitor := bufio.NewScanner(entrada)
	for i, texto := range exemplos {
		fmt.Fprintf(saida, "\n%s\nCódigo do autenticador (um código novo para cada mensagem): ", texto)
		if !leitor.Scan() {
			break
		}
		f.Incluir(novaOrdem(i+1, texto, strings.TrimSpace(leitor.Text()), time.Now()))
	}
	fmt.Fprintln(saida, "\nMensagens na fila. As respostas aparecem aqui. Ctrl+C encerra.")
	select {
	case <-ctx.Done():
		return nil
	case err := <-erro:
		return err
	}
}
