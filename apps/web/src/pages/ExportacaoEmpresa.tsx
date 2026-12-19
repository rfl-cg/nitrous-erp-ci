import { ApiError } from "@nitrous/api-client";
import { DownloadSimple, Export } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { dataHoraBR } from "../lib/format";
import { tamanhoArquivo } from "../lib/numeros";
import { duasEtapas } from "../lib/duas-etapas";
import { errosDeCampos, msgErroSimples } from "../lib/erro";
import { api } from "../lib/session";
import { Empty, Field, Input, Modal, Spinner, useToast } from "../ui/ui";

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
        Leve os dados da sua empresa com você: um arquivo ZIP com um CSV por assunto (cadastros, itens, pedidos, financeiro e estoque), os XML das notas fiscais, os anexos, todas as demais tabelas como estão no banco (pasta dados-brutos) e um LEIAME com o dicionário das colunas. Senhas, chaves de API, certificados e tokens nunca entram. O arquivo fica disponível por 7 dias, só para administradores logados, e avisamos no sino e por e-mail quando estiver pronto.
      </p>
      <section className="seg-card reveal" aria-label="Exportar os dados da empresa">
        <h3>Exportar os dados da empresa</h3>
        <p className="muted seg-nota">Pode ser pedida uma vez por dia. Por segurança, pedimos a sua senha{" "}(e o código da verificação em duas etapas, se estiver ligada).</p>
        {q.data?.pode_pedir_em && !q.data.em_andamento && !livre && <p className="seg-nota" data-testid="exp-aguarde">Você poderá pedir de novo a partir de {dataHoraBR(q.data.pode_pedir_em)}.</p>}
        {q.data?.em_andamento && <p className="seg-nota" data-testid="exp-andamento">Há uma exportação sendo gerada. Você pode sair desta tela: avisaremos quando ficar pronta.</p>}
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
        {q.data && q.data.exportacoes.length === 0 && <Empty title="Nenhuma exportação ainda" text="Quando você pedir, ela aparece aqui." />}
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
                  {x.status === "gerando" && !x.na_fila && x.progresso > 0 && ` · ${x.progresso} arquivo(s) gravados`}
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
        <Reconfirmar
          titulo="Confirme que é você"
          acao="Exportar"
          fechar={() => setAbrir(false)}
          enviar={(corpo) => api.call(api.client.POST("/configuracoes/exportacao-empresa", { body: corpo }))}
          aoConcluir={() => {
            setAbrir(false);
            toast("Exportação iniciada. Avisaremos quando ficar pronta.");
            void qc.invalidateQueries({ queryKey: ["exportacao-empresa"] });
          }}
        />
      )}
      {baixando && (
        <Reconfirmar
          titulo="Confirme para baixar"
          acao="Baixar"
          fechar={() => setBaixando(null)}
          enviar={(corpo) => api.call(api.client.POST("/configuracoes/exportacao-empresa/{id}/baixar", { params: { path: { id: baixando.id } }, body: corpo }))}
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

type Corpo = { senha: string; codigo?: string; metodo?: "app" | "enviado" };
type Estado2fa = { ativada: boolean; codigo_ativo: boolean };

function Reconfirmar({ titulo, acao, fechar, enviar, aoConcluir }: { titulo: string; acao: string; fechar: () => void; enviar: (c: Corpo) => Promise<unknown>; aoConcluir: (r: unknown) => void }) {
  const [senha, setSenha] = useState("");
  const [codigo, setCodigo] = useState("");
  const [metodo, setMetodo] = useState<"app" | "enviado" | null>(null);
  const [aviso, setAviso] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [enviando, setEnviando] = useState(false);
  // erro-silencioso: sem o estado do 2FA o campo de código some, mas o servidor exige o código e devolve o erro no próprio formulário
  const f2 = useQuery({ queryKey: ["2fa-estado"], queryFn: () => duasEtapas.estado() as Promise<Estado2fa> });
  const temApp = !!f2.data?.ativada;
  const temEnviado = !!f2.data?.codigo_ativo;
  const exigeCodigo = temApp || temEnviado;
  const via = metodo ?? (temApp ? "app" : "enviado");

  async function pedirCodigo() {
    setErros({});
    try {
      const r = (await duasEtapas.enviarCodigo()) as { destino?: string };
      setMetodo("enviado");
      setAviso(`Enviamos um código${r.destino ? ` para ${r.destino}` : ""}. Digite-o abaixo.`);
    } catch (e) {
      setErros({ geral: msgErroSimples(e, "Não foi possível enviar o código.") });
    }
  }
  async function confirmar(ev: React.FormEvent) {
    ev.preventDefault();
    setErros({});
    setEnviando(true);
    try {
      aoConcluir(await enviar({ senha, codigo: codigo || undefined, metodo: exigeCodigo ? via : undefined }));
    } catch (e) {
      if (e instanceof ApiError) setErros(errosDeCampos(e, "geral"));
      else setErros({ geral: "Não foi possível concluir." });
    } finally {
      setEnviando(false);
    }
  }
  return (
    <Modal open onClose={fechar} title={titulo}>
      <form className="auth-form" onSubmit={confirmar} data-testid="exp-form">
        <p className="muted">Digite a sua senha para continuar. Esta ação mexe em todos os dados da empresa.</p>
        <Field label="Senha atual" error={erros.senha_atual ?? erros.senha}>
          <Input kind="senha" type="password" autoComplete="current-password" value={senha} onChange={(e) => setSenha(e.target.value)} required autoFocus data-testid="exp-senha" />
        </Field>
        {exigeCodigo && (
          <Field
            label={via === "app" ? "Código de duas etapas" : "Código recebido"}
            hint={via === "app" ? "Do aplicativo autenticador, ou um código de recuperação (letras e números)." : aviso || "Peça o código e digite-o aqui."}
            error={erros.codigo}
          >
            <Input type="text" inputMode="text" autoCapitalize="characters" autoCorrect="off" spellCheck={false} autoComplete="one-time-code" value={codigo} onChange={(e) => setCodigo(e.target.value)} required data-testid="exp-codigo" />
          </Field>
        )}
        {exigeCodigo && temEnviado && (
          <div className="exp-metodos">
            <button type="button" className="btn ghost" onClick={pedirCodigo} data-testid="exp-enviar-codigo">
              Enviar um código por mensagem
            </button>
            {temApp && via === "enviado" && (
              <button type="button" className="btn ghost" onClick={() => { setMetodo("app"); setAviso(""); }}>
                Usar o aplicativo
              </button>
            )}
          </div>
        )}
        {erros.geral && <div className="seg-erro" role="alert">{erros.geral}</div>}
        <div className="exp-acoes">
          <button type="button" className="btn ghost" onClick={fechar}>Cancelar</button>
          <button className="btn primary" disabled={enviando || !senha} data-testid="exp-confirmar">{acao}</button>
        </div>
      </form>
    </Modal>
  );
}
