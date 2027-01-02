import { DownloadSimple, Export } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { dataHoraBR } from "../lib/format";
import { tamanhoArquivo } from "../lib/numeros";
import { api } from "../lib/session";
import { corpoDeSenha, ReconfirmarIdentidade } from "../ui/ReconfirmarIdentidade";
import { Empty, Spinner, useToast } from "../ui/ui";

// EXP-01: Configurações › Segurança › Exportar os dados. Só administrador. O pedido reconfirma a senha (e o código de duas etapas, se ligado);
// o ZIP é montado em segundo plano, fica guardado por 7 dias e só se baixa logado.

type Exp = {
  id: string;
  status: "gerando" | "pronta" | "falhou" | "expirada";
  na_fila: boolean;
  minha: boolean;
  erro: string;
  progresso: number;
  bytes: number;
  sha256: string;
  nome_arquivo: string;
  disponivel: boolean;
  expira_em: string | null;
  baixado_em: string | null;
  email_status: string;
  solicitante_nome: string;
  criado_em: string;
};
type Situacao = { exportacoes: Exp[]; pode_pedir_em: string | null; em_andamento: boolean; dias_validos: number };

const ROTULO: Record<Exp["status"], { texto: string; classe: string }> = {
  gerando: { texto: "Gerando…", classe: "s-wait" },
  pronta: { texto: "Pronta", classe: "s-ok" },
  falhou: { texto: "Falhou", classe: "s-cancel" },
  expirada: { texto: "Expirada", classe: "s-draft" },
};

export function ExportacaoEmpresa() {
  const toast = useToast();
  const qc = useQueryClient();
  const [abrir, setAbrir] = useState(false);
  const [baixando, setBaixando] = useState<Exp | null>(null);
  const q = useQuery({
    queryKey: ["exportacao-empresa"],
    queryFn: () => api.call(api.client.GET("/configuracoes/exportacao-empresa")) as Promise<Situacao>,
    refetchInterval: (c) => (c.state.data?.em_andamento ? 1500 : false),
  });
  const livre = q.data && !q.data.em_andamento && (!q.data.pode_pedir_em || new Date(q.data.pode_pedir_em) <= new Date());

  return (
    <>
      <p className="muted seg-intro">
        Exportação dos dados da empresa: um arquivo ZIP com um CSV por assunto (cadastros, itens, pedidos, financeiro e estoque), os XML das notas fiscais, os anexos, todas as demais tabelas no formato do banco (pasta dados-brutos) e um LEIAME com o dicionário das colunas. Senhas, chaves de API, certificados e tokens nunca são incluídos. O arquivo fica disponível por 7 dias, somente para administradores conectados; o aviso de conclusão é enviado ao sino e por e-mail.
      </p>
      <section className="seg-card reveal" aria-label="Exportar os dados da empresa">
        <h3>Exportar os dados da empresa</h3>
        <p className="muted seg-nota">Pode ser solicitada uma vez por dia. Por segurança, é necessário informar a senha{" "}(e o código da verificação em duas etapas, se estiver ativada).</p>
        {q.data?.pode_pedir_em && !q.data.em_andamento && !livre && <p className="seg-nota" data-testid="exp-aguarde">Você poderá solicitar novamente a partir de {dataHoraBR(q.data.pode_pedir_em)}.</p>}
        {q.data?.em_andamento && <p className="seg-nota" data-testid="exp-andamento">Há uma exportação sendo gerada. Você pode sair desta tela: haverá um aviso quando ficar pronta.</p>}
        <div className="seg-rodape seg-rodape-esq">
          <button className="btn primary" onClick={() => setAbrir(true)} disabled={!livre} data-testid="exp-pedir">
            <Export size={18} aria-hidden /> Exportar os dados da empresa
          </button>
        </div>
      </section>

      <section className="seg-card reveal" aria-label="Histórico das exportações">
        <h3>Exportações</h3>
        {q.isPending && <Spinner />}
        {q.error && <div className="seg-erro" role="alert">Não foi possível carregar as exportações.</div>}
        {q.data && q.data.exportacoes.length === 0 && <Empty title="Nenhuma exportação ainda" text="As exportações solicitadas aparecem aqui." />}
        <ul className="exp-lista" data-testid="exp-lista">
          {q.data?.exportacoes.map((x) => (
            <li key={x.id} className="exp-item" data-testid={`exp-${x.status}`}>
              <div className="exp-info">
                <b>{dataHoraBR(x.criado_em)}</b>
                <span className={`chip ${ROTULO[x.status].classe}`}>{x.na_fila ? "Na fila" : ROTULO[x.status].texto}</span>
                <small className="muted">
                  {x.solicitante_nome}
                  {x.status === "pronta" && ` · ${tamanhoArquivo(x.bytes)}`}
                  {x.status === "pronta" && x.expira_em && ` · baixe até ${dataHoraBR(x.expira_em)}`}
                  {x.status === "gerando" && !x.na_fila && x.progresso > 0 && ` · ${x.progresso} arquivo(s) salvos`}
                </small>
                {x.status === "falhou" && <small className="exp-erro">{x.erro}</small>}
                {x.status === "pronta" && x.sha256 && <small className="muted exp-hash">SHA-256: {x.sha256}</small>}
              </div>
              {x.disponivel && x.minha && (
                <button className="btn" onClick={() => setBaixando(x)} data-testid="exp-baixar">
                  <DownloadSimple size={18} aria-hidden /> Baixar ZIP
                </button>
              )}
            </li>
          ))}
        </ul>
      </section>
      {abrir && (
        <ReconfirmarIdentidade
          titulo="Confirme que é você"
          acao="Exportar"
          fechar={() => setAbrir(false)}
          enviar={(corpo) => api.call(api.client.POST("/configuracoes/exportacao-empresa", { body: corpoDeSenha(corpo) }))}
          aoConcluir={() => {
            setAbrir(false);
            toast("Exportação iniciada. Haverá um aviso quando ficar pronta.");
            void qc.invalidateQueries({ queryKey: ["exportacao-empresa"] });
          }}
        />
      )}
      {baixando && (
        <ReconfirmarIdentidade
          titulo="Confirme para baixar"
          acao="Baixar"
          fechar={() => setBaixando(null)}
          enviar={(corpo) => api.call(api.client.POST("/configuracoes/exportacao-empresa/{id}/baixar", { params: { path: { id: baixando.id } }, body: corpoDeSenha(corpo) }))}
          aoConcluir={(r) => {
            setBaixando(null);
            // o navegador baixa em fluxo, direto do servidor, por um link de uso único (nada passa pela memória da página)
            window.location.assign((r as { url: string }).url);
            toast("Download iniciado.");
            void qc.invalidateQueries({ queryKey: ["exportacao-empresa"] });
          }}
        />
      )}
    </>
  );
}
