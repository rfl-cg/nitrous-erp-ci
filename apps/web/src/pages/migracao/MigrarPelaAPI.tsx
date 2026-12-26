import { msgErro } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { ArrowsClockwise, CheckCircle, CloudArrowDown, DownloadSimple, Key, Plugs, Prohibit, Storefront } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useEffect, useMemo, useState } from "react";
import { brl, dataBR, dataHoraBR, contagem } from "../../lib/format";
import { hojeISO, somaDias } from "../../lib/datas";
import { inteiro } from "../../lib/numeros";
import { PreviaMigracaoAPI, type Previa } from "./PreviaMigracaoAPI";
import { api } from "../../lib/session";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Field, Input, Select, Spinner, Tabs, useConfirm, useToast } from "../../ui/ui";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import "./migracao-api.css";
import { useLojas } from "../../lib/listas-apoio";
import { BotoesPagina } from "../../ui/Paginacao";
import { totalPaginas } from "../../lib/paginacao";

const POR_PAGINA = 20;

const ConferenciaMigracao = lazy(() => import("./ConferenciaMigracao").then((m) => ({ default: m.ConferenciaMigracao })));

type Conexao = Schemas["ConexaoGC"];
type Recurso = Schemas["RecursoGC"];
type Execucao = Schemas["ExecucaoGC"];
type Historico = Schemas["HistoricoGC"];

const GRUPOS: { id: Recurso["grupo"]; titulo: string }[] = [
  { id: "cadastros", titulo: "Cadastros" },
  { id: "estoque", titulo: "Estoque" },
  { id: "contas", titulo: "Contas em aberto" },
  { id: "historico", titulo: "Histórico (só consulta)" },
];

const STATUS: Record<Execucao["status"], { txt: string; cls: string }> = {
  pendente: { txt: "Na fila", cls: "s-wait" },
  executando: { txt: "Migrando", cls: "s-info" },
  concluida: { txt: "Concluída", cls: "s-ok" },
  cancelada: { txt: "Cancelada", cls: "s-draft" },
  interrompida: { txt: "Interrompida", cls: "s-cancel" },
};

const TIPOS_HIST: Record<Historico["tipo"], string> = {
  venda: "Venda", orcamento: "Orçamento", compra: "Compra", nfe: "NF-e", nfce: "NFC-e", nfse: "NFS-e", nfe_entrada: "Nota recebida", recebimento: "Recebimento", pagamento: "Pagamento",
  receber_aberto: "A receber não conferida", pagar_aberto: "A pagar não conferida",
};

const ativa = (x?: Execucao) => x?.status === "pendente" || x?.status === "executando";

/** O atraso que ainda entra como conta em aberto quando a data fica vazia (o servidor usa o mesmo: DiasDoCorte). */
const DIAS_DO_CORTE = 90;

/** Quantos registros o GestãoClick tem de cada recurso. O histórico é contado depois, para os cadastros aparecerem logo. */
function useContagens(recursos: Recurso[] | undefined, historico: boolean, chave: string, ligado: boolean) {
  const lista = (recursos ?? []).filter((r) => (r.grupo === "historico") === historico).map((r) => r.chave);
  return useQuery({
    queryKey: ["gc-contagens", historico, chave, lista],
    queryFn: () => api.call(api.client.GET("/migracao-gestaoclick/api/contagens", { params: { query: { recursos: lista } }, querySerializer: { array: { style: "form", explode: false } } })),
    enabled: ligado && lista.length > 0,
    staleTime: 10 * 60_000,
    retry: false,
    refetchOnWindowFocus: false,
  });
}

/** Migração pela API oficial do GestãoClick (I-21): os tokens ficam cifrados no servidor e nunca voltam para a tela. */
export function MigrarPelaAPI({ onSujo }: { /** Há tokens colados e ainda não guardados (quem embute avisa antes de sair). */ onSujo?: (sujo: boolean) => void } = {}) {
  const toast = useToast();
  const { baixar } = useBaixarArquivo();
  const { confirm, node: confirmacao } = useConfirm();
  const qc = useQueryClient();
  const conexao = useQuery({ queryKey: ["gc-conexao"], queryFn: () => api.call(api.client.GET("/migracao-gestaoclick/api/conexao")) });
  const recursos = useQuery({ queryKey: ["gc-recursos"], queryFn: () => api.call(api.client.GET("/migracao-gestaoclick/api/recursos")) });
  const lojas = useLojas();
  const execucoes = useQuery({
    queryKey: ["gc-execucoes"],
    queryFn: () => api.call(api.client.GET("/migracao-gestaoclick/api/execucoes")),
    refetchInterval: (q) => (ativa(q.state.data?.[0]) ? 1500 : false),
  });
  const [trocar, setTrocar] = useState(false);
  const [tokens, setTokens] = useState({ access_token: "", secret_access_token: "" });
  const [mapa, setMapa] = useState<Record<string, string>>({});
  const [escolhidos, setEscolhidos] = useState<string[]>([]);
  const [desde, setDesde] = useState("");
  const [contasDesde, setContasDesde] = useState("");
  const [pagas, setPagas] = useState<Set<string>>(new Set());
  const [previa, setPrevia] = useState<{ dados: Previa; chave: string; pagas: Set<string> } | null>(null);
  const [ocupado, setOcupado] = useState<string | null>(null);
  const [aba, setAba] = useState<"andamento" | "historico">("andamento");

  const digitouTokens = !!(tokens.access_token || tokens.secret_access_token);
  useEffect(() => {
    onSujo?.(digitouTokens);
    return () => onSujo?.(false);
  }, [onSujo, digitouTokens]);

  const c: Conexao | undefined = conexao.data;
  useEffect(() => {
    if (c) setMapa(Object.fromEntries(Object.entries(c.mapa_lojas ?? {}).map(([k, v]) => [k, String(v)])));
  }, [c]);
  const atual = execucoes.data?.[0];
  const rodando = ativa(atual);
  const testada = c?.teste_ok === true;
  const mapaLimpo = useMemo(() => Object.fromEntries(Object.entries(mapa).filter(([, v]) => v)), [mapa]);
  const comContas = escolhidos.some((x) => x === "contas_receber" || x === "contas_pagar");
  const corpo = () => ({
    recursos: escolhidos,
    mapa_lojas: mapaLimpo,
    opcoes: { historico_desde: desde || undefined, contas_desde: (comContas && contasDesde) || undefined, contas_desmarcadas: comContas && pagas.size ? [...pagas] : undefined },
  });
  // a prévia vale para as escolhas com que foi feita (desmarcar uma conta não a invalida)
  const chavePrevia = JSON.stringify([[...escolhidos].sort(), mapaLimpo, desde, contasDesde]);
  const previaEmDia = previa?.chave === chavePrevia;
  const faltaPreviaDasContas = comContas && !previaEmDia;
  const chaveContagem = JSON.stringify([c?.mapa_lojas, c?.testado_em]);
  const contagens = useContagens(recursos.data, false, chaveContagem, testada);
  const contagensHist = useContagens(recursos.data, true, chaveContagem, testada && !contagens.isPending);
  const quantidade = (r: Recurso) => {
    const q = r.grupo === "historico" ? contagensHist : contagens;
    const t = q.data?.totais.find((x) => x.recurso === r.chave);
    if (t) return t.parcial && t.total === 0 ? "sem acesso" : `${inteiro(t.total)}${t.parcial ? " (parcial)" : ""}`;
    return q.isError ? "?" : "contando…";
  };
  const marcarPagas = (ids: string[], paga: boolean) =>
    setPagas((antes) => {
      const depois = new Set(antes);
      for (const id of ids) paga ? depois.add(id) : depois.delete(id);
      return depois;
    });

  const acao = async (nome: string, fn: () => Promise<unknown>) => {
    setOcupado(nome);
    try {
      await fn();
    } finally {
      setOcupado(null);
    }
  };

  const salvarTokens = () =>
    acao("tokens", async () => {
      try {
        await api.call(api.client.PUT("/migracao-gestaoclick/api/conexao", { body: tokens }));
        setTokens({ access_token: "", secret_access_token: "" });
        setTrocar(false);
        // logo depois de guardar, confere se o GestãoClick aceita
        const t = await api.call(api.client.POST("/migracao-gestaoclick/api/conexao/testar"));
        qc.setQueryData(["gc-conexao"], t);
        toast(t.teste_ok ? t.teste_mensagem : "Tokens guardados, mas o teste falhou. Veja o motivo abaixo.", t.teste_ok ? undefined : "erro");
      } catch (e) {
        toast(msgErro(e, "Não foi possível guardar os tokens."), "erro");
        qc.invalidateQueries({ queryKey: ["gc-conexao"] });
      }
    });

  const testar = () =>
    acao("testar", async () => {
      try {
        const t = await api.call(api.client.POST("/migracao-gestaoclick/api/conexao/testar"));
        qc.setQueryData(["gc-conexao"], t);
        toast(t.teste_mensagem, t.teste_ok ? undefined : "erro");
      } catch (e) {
        toast(msgErro(e, "Não foi possível testar a conexão."), "erro");
      }
    });

  const remover = async () => {
    if (!(await confirm("Apagar os tokens?", "O que já foi migrado fica. Para migrar de novo, cole os tokens outra vez.", "Apagar tokens", true))) return;
    await acao("remover", async () => {
      try {
        await api.call(api.client.DELETE("/migracao-gestaoclick/api/conexao"));
        qc.invalidateQueries({ queryKey: ["gc-conexao"] });
        toast("Tokens apagados.");
      } catch (e) {
        toast(msgErro(e, "Não foi possível apagar os tokens."), "erro");
      }
    });
  };

  const salvarMapa = () =>
    acao("mapa", async () => {
      try {
        const r = await api.call(api.client.PUT("/migracao-gestaoclick/api/conexao/lojas", { body: { mapa_lojas: mapaLimpo } }));
        qc.setQueryData(["gc-conexao"], r);
        toast("Lojas ligadas.");
      } catch (e) {
        toast(msgErro(e, "Não foi possível salvar as lojas."), "erro");
      }
    });

  const conferir = () =>
    acao("previa", async () => {
      try {
        const dados = await api.call(api.client.POST("/migracao-gestaoclick/api/previa", { body: corpo() }));
        setPrevia({ dados, chave: chavePrevia, pagas: new Set(pagas) });
      } catch (e) {
        toast(msgErro(e, "Não foi possível fazer a prévia."), "erro");
      }
    });

  const migrar = async () => {
    const trazer = (recursos.data ?? []).filter((r) => escolhidos.includes(r.chave)).map((r) => `${r.titulo} (${quantidade(r)})`);
    let contas = "";
    if (comContas && previa?.dados.contas) {
      // as desmarcadas depois da prévia saem da conta do que entra em aberto
      const revisadas = previa.dados.contas.revisao;
      const entram = previa.dados.contas.resumo.reduce((n, r) => n + r.entram, 0) - revisadas.filter((x) => pagas.has(x.externo_id) && !previa.pagas.has(x.externo_id)).length + revisadas.filter((x) => !pagas.has(x.externo_id) && previa.pagas.has(x.externo_id)).length;
      contas = ` ${contagem(entram, "conta entra em aberto", "contas entram em aberto")}; ninguém é cobrado nem avisado.`;
    }
    if (!(await confirm("Migrar agora?", `Vai trazer: ${trazer.join(", ")}.${contas} A migração roda no servidor: pode fechar a tela e voltar depois. Rodar de novo não duplica nada.`, "Migrar"))) return;
    await acao("migrar", async () => {
      try {
        await api.call(api.client.POST("/migracao-gestaoclick/api/execucoes", { body: corpo() }));
        setPrevia(null);
        setAba("andamento");
        qc.invalidateQueries({ queryKey: ["gc-execucoes"] });
      } catch (e) {
        toast(msgErro(e, "Não foi possível iniciar a migração."), "erro");
      }
    });
  };

  const sobreExecucao = (id: string, op: "cancelar" | "retomar") =>
    acao(op + id, async () => {
      try {
        if (op === "cancelar") await api.call(api.client.POST("/migracao-gestaoclick/api/execucoes/{id}/cancelar", { params: { path: { id } } }));
        else await api.call(api.client.POST("/migracao-gestaoclick/api/execucoes/{id}/retomar", { params: { path: { id } } }));
        qc.invalidateQueries({ queryKey: ["gc-execucoes"] });
      } catch (e) {
        toast(msgErro(e, "Não foi possível fazer isso agora."), "erro");
      }
    });

  const relatorio = (id: string) => baixar(`/migracao-gestaoclick/api/execucoes/${id}/relatorio`, { falha: "Não foi possível baixar o relatório de erros." });

  // quando uma execução termina, os cadastros e o histórico mudaram
  useEffect(() => {
    if (atual && !rodando) for (const k of [["clientes"], ["fornecedores"], ["produtos"], ["financeiro"], ["gc-historico"], ["gc-conferencias"]]) qc.invalidateQueries({ queryKey: k });
  }, [atual?.status, atual, rodando, qc]);

  if (conexao.isPending) return <Spinner />;
  // sem isto a falha parecia conexão nunca feita e pedia os tokens de novo, por cima dos guardados (TD-ERRO-LISTAS-e)
  if (!c && estadoDaLista(conexao, false) === "erro") return <ErroCarregar q={conexao} oque="a conexão com o GestãoClick" />;
  const alternar = (chave: string) => setEscolhidos((l) => (l.includes(chave) ? l.filter((x) => x !== chave) : [...l, chave]));
  const opcoesLoja = [{ value: "", label: "Não migrar esta loja" }, ...(lojas.data ?? []).filter((l) => l.ativo !== false).map((l) => ({ value: l.id, label: l.nome }))];

  return (
    <div className="gc-api">
      {confirmacao}
      <section className="fsec reveal" aria-labelledby="gc-conexao">
        <header>
          <h2 id="gc-conexao">
            <Key className="ic" /> Tokens da API
          </h2>
          <p>
            No GestãoClick, abra <b>Meus aplicativos</b> (ícone no alto da tela) › <b>API</b> e gere o <b>Access Token</b> e o <b>Secret Access Token</b>. Cole os dois aqui: eles ficam cifrados
            no servidor e nunca mais aparecem, nem para você.
          </p>
        </header>
        {c?.configurada && !trocar ? (
          <div className="gc-conectado">
            <div className="gc-linha">
              <span className={`status ${c.teste_ok ? "s-ok" : c.teste_ok === false ? "s-cancel" : "s-draft"}`} data-testid="gc-status-conexao">
                {c.teste_ok ? "Conectado" : c.teste_ok === false ? "Falhou" : "Não testado"}
              </span>
              <span>
                Tokens guardados <span className="muted">(final …{c.final_access})</span>
              </span>
              {c.testado_em && <small className="muted">testado em {dataHoraBR(c.testado_em)}</small>}
            </div>
            {c.teste_mensagem && <p className={c.teste_ok ? "muted" : "gc-erro"}>{c.teste_mensagem}</p>}
            <div className="gc-acoes">
              <button className="btn primary" onClick={testar} disabled={!!ocupado} data-testid="gc-testar">
                <Plugs className="ic" /> {ocupado === "testar" ? "Testando…" : "Testar conexão"}
              </button>
              <button className="btn" onClick={() => setTrocar(true)}>
                Trocar tokens
              </button>
              <button className="btn ghost" onClick={remover} disabled={!!ocupado || rodando}>
                Apagar tokens
              </button>
            </div>
          </div>
        ) : (
          <form
            className="fgrid"
            autoComplete="off"
            onSubmit={(e) => {
              e.preventDefault();
              salvarTokens();
            }}
          >
            <Field label="Access Token" req>
              <Input kind="senha" type="password" autoComplete="off" spellCheck={false} value={tokens.access_token} onChange={(e) => setTokens({ ...tokens, access_token: e.target.value.trim() })} data-testid="gc-access" />
            </Field>
            <Field label="Secret Access Token" req>
              <Input kind="senha" type="password" autoComplete="off" spellCheck={false} value={tokens.secret_access_token} onChange={(e) => setTokens({ ...tokens, secret_access_token: e.target.value.trim() })} data-testid="gc-secret" />
            </Field>
            <div className="gc-acoes s2">
              <button className="btn primary" type="submit" disabled={!!ocupado || tokens.access_token.length < 8 || tokens.secret_access_token.length < 8} data-testid="gc-salvar-tokens">
                {ocupado === "tokens" ? "Guardando…" : "Guardar e testar"}
              </button>
              {c?.configurada && (
                <button className="btn ghost" type="button" onClick={() => setTrocar(false)}>
                  Cancelar
                </button>
              )}
            </div>
          </form>
        )}
      </section>

      {c?.configurada && (c.lojas_gc?.length ?? 0) > 0 && (
        <section className="fsec reveal" aria-labelledby="gc-lojas">
          <header>
            <h2 id="gc-lojas">
              <Storefront className="ic" /> Lojas
            </h2>
            <p>Diga qual loja do Nitrous recebe cada loja do GestãoClick (estoque, contas e histórico). Loja sem par não é migrada.</p>
          </header>
          <ErroOpcoes q={lojas} oque="as lojas do Nitrous" />
          <div className="fgrid">
            {c.lojas_gc.map((l) => (
              <Field key={l.id} label={`${l.nome} (GestãoClick)`}>
                <Select value={mapa[l.id] ?? ""} onChange={(e) => setMapa({ ...mapa, [l.id]: e.target.value })} options={opcoesLoja} aria-label={`Loja do Nitrous para ${l.nome}`} />
              </Field>
            ))}
          </div>
          <div className="gc-acoes">
            <button className="btn" onClick={salvarMapa} disabled={!!ocupado} data-testid="gc-salvar-lojas">
              {ocupado === "mapa" ? "Salvando…" : "Salvar lojas"}
            </button>
          </div>
        </section>
      )}

      {testada && <ErroOpcoes q={recursos} oque="o que dá para migrar" />}
      <ErroOpcoes q={execucoes} oque="o andamento das migrações" />
      {testada && recursos.data && (
        <section className="fsec reveal" aria-labelledby="gc-oque">
          <header>
            <h2 id="gc-oque">
              <CloudArrowDown className="ic" /> O que migrar
            </h2>
            <p>
              Nada vem marcado: escolha o que trazer. O GestãoClick só é lido, nada muda lá. A migração segue a ordem das dependências (cadastros, estoque, contas, histórico), e o histórico entra só para consulta: não mexe no estoque, não lança no financeiro e não emite nota.
            </p>
          </header>
          <ErroOpcoes q={contagens} oque="quantos registros há no GestãoClick" />
          <ErroOpcoes q={contagensHist} oque="quanto histórico há no GestãoClick" />
          <div className="gc-grupos">
            {GRUPOS.map((g) => {
              const doGrupo = recursos.data.filter((r) => r.grupo === g.id);
              return (
                <fieldset key={g.id} className="gc-grupo">
                  <legend>{g.titulo}</legend>
                  {doGrupo.map((r) => (
                    <label key={r.chave} className="gc-recurso" title={r.descricao}>
                      <input type="checkbox" checked={escolhidos.includes(r.chave)} onChange={() => alternar(r.chave)} data-testid={`gc-recurso-${r.chave}`} />
                      <span>
                        <span className="gc-recurso-cab">
                          {r.titulo}
                          <span className="gc-qtd" data-testid={`gc-qtd-${r.chave}`}>
                            {quantidade(r)}
                          </span>
                        </span>
                        <small className="muted">{r.descricao}</small>
                      </span>
                    </label>
                  ))}
                </fieldset>
              );
            })}
          </div>
          <div className="fgrid" style={{ marginTop: 12 }}>
            {comContas && (
              <Field label="Contas vencidas a partir de" hint={`Vazio = ${DIAS_DO_CORTE} dias antes do dia da migração (hoje: ${dataBR(somaDias(hojeISO(), -DIAS_DO_CORTE))})`}>
                <Input kind="data" value={contasDesde} onChange={(e) => setContasDesde(e.target.value)} data-testid="gc-contas-desde" />
              </Field>
            )}
            <Field label="Histórico a partir de" hint="Vazio = todo o histórico">
              <Input kind="data" value={desde} onChange={(e) => setDesde(e.target.value)} />
            </Field>
          </div>
          <div className="gc-acoes">
            <button className="btn" onClick={conferir} disabled={!!ocupado || rodando || escolhidos.length === 0} data-testid="gc-previa">
              {ocupado === "previa" ? "Conferindo no GestãoClick…" : "Conferir (prévia)"}
            </button>
            <button className="btn primary" onClick={migrar} disabled={!!ocupado || rodando || escolhidos.length === 0 || faltaPreviaDasContas} data-testid="gc-migrar">
              {rodando ? "Migração em andamento" : "Migrar"}
            </button>
          </div>
          {escolhidos.length === 0 ? (
            <p className="muted">Marque o que trazer para conferir ou migrar.</p>
          ) : faltaPreviaDasContas ? (
            <p className="muted" role="status">
              Para migrar contas em aberto, confira a prévia antes: ela mostra as contas por idade e as vencidas para revisar.
            </p>
          ) : previa && !previaEmDia ? (
            <p className="muted" role="status">
              As escolhas mudaram depois da prévia: confira de novo.
            </p>
          ) : null}
          {previa && <PreviaMigracaoAPI previa={previa.dados} lojas={c?.lojas_gc ?? []} pagas={pagas} onPaga={marcarPagas} />}
        </section>
      )}

      {(execucoes.data?.length ?? 0) > 0 && (
        <section className="fsec reveal" aria-label="Migrações pela API">
          <Tabs
            items={[
              { value: "andamento", label: "Andamento" },
              { value: "historico", label: "Histórico importado" },
            ]}
            value={aba}
            onChange={setAba}
          />
          {aba === "andamento" ? (
            <div className="gc-execucoes">
              {(execucoes.data ?? []).slice(0, 5).map((x, i) => (
                <ExecucaoCartao key={x.id} x={x} aberta={i === 0} ocupado={ocupado} onCancelar={() => sobreExecucao(x.id, "cancelar")} onRetomar={() => sobreExecucao(x.id, "retomar")} onRelatorio={() => relatorio(x.id)} />
              ))}
            </div>
          ) : (
            <HistoricoTabela />
          )}
        </section>
      )}

      {(execucoes.data?.length ?? 0) > 0 && (
        <Suspense fallback={<Spinner />}>
          <ConferenciaMigracao rodando={rodando} concluidaEm={atual?.concluido_em} />
        </Suspense>
      )}
    </div>
  );
}

function ExecucaoCartao({ x, aberta, ocupado, onCancelar, onRetomar, onRelatorio }: { x: Execucao; aberta: boolean; ocupado: string | null; onCancelar: () => void; onRetomar: () => void; onRelatorio: () => void }) {
  const st = STATUS[x.status];
  const lidos = x.progresso.reduce((s, p) => s + p.lidos, 0);
  const total = x.progresso.reduce((s, p) => s + p.total, 0);
  return (
    <details className="gc-exec" open={aberta} data-testid="gc-execucao">
      <summary>
        <span className={`status ${st.cls}`}>{x.cancelando ? "Cancelando…" : st.txt}</span>
        <span>{dataHoraBR(x.criado_em)}</span>
        <small className="muted">
          {lidos} de {total || "?"} lidos · {contagem(x.qtd_erros, "erro", "erros")}
        </small>
      </summary>
      {x.mensagem && <p className={x.status === "interrompida" ? "gc-erro" : "muted"}>{x.mensagem}</p>}
      <ul className="gc-progresso">
        {x.progresso.map((p) => {
          const frac = p.status === "concluido" ? 1 : p.total > 0 ? Math.min(p.lidos / p.total, 1) : 0;
          return (
            <li key={p.recurso}>
              <div className="gc-progresso-cab">
                <span>
                  {p.status === "concluido" && <CheckCircle className="ic sm" weight="fill" />} {p.titulo}
                </span>
                <small className="muted">
                  {p.criados} novos · {p.atualizados} atualizados · {p.ignorados} sem mudança{p.historico ? ` · ${p.historico} só para consulta` : ""}
                  {p.avisos ? ` · ${contagem(p.avisos, "aviso", "avisos")}` : ""}
                  {p.erros ? ` · ${contagem(p.erros, "erro", "erros")}` : ""}
                </small>
              </div>
              <div className="gc-barra" role="progressbar" aria-label={p.titulo} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(frac * 100) /* guarda-arred: barra de progresso em % */}>
                <span style={{ transform: `scaleX(${frac})` }} />
              </div>
            </li>
          );
        })}
      </ul>
      <div className="gc-acoes">
        {(x.status === "pendente" || x.status === "executando") && !x.cancelando && (
          <button className="btn" onClick={onCancelar} disabled={!!ocupado}>
            <Prohibit className="ic" /> Cancelar
          </button>
        )}
        {x.status === "interrompida" && (
          <button className="btn primary" onClick={onRetomar} disabled={!!ocupado} data-testid="gc-retomar">
            <ArrowsClockwise className="ic" /> Retomar
          </button>
        )}
        {(x.qtd_erros > 0 || x.progresso.some((p) => p.avisos > 0)) && (
          <button className="btn ghost" onClick={onRelatorio}>
            <DownloadSimple className="ic" /> {x.qtd_erros > 0 ? "Relatório de erros" : "Relatório de avisos"}
          </button>
        )}
      </div>
    </details>
  );
}

function HistoricoTabela() {
  const [tipo, setTipo] = useState("");
  const [pagina, setPagina] = useState(1);
  const h = useQuery({
    queryKey: ["gc-historico", tipo, pagina],
    queryFn: () => api.call(api.client.GET("/migracao-gestaoclick/api/historico", { params: { query: { tipo: (tipo || undefined) as Historico["tipo"] | undefined, page: pagina, per_page: POR_PAGINA } } })),
  });
  const total = h.data?.total ?? 0;
  const itens = h.data?.items ?? [];
  return (
    <div className="gc-hist">
      <div className="fgrid">
        <Field label="Tipo">
          <Select
            value={tipo}
            onChange={(e) => {
              setTipo(e.target.value);
              setPagina(1);
            }}
            options={[{ value: "", label: "Todos" }, ...Object.entries(TIPOS_HIST).map(([value, label]) => ({ value, label }))]}
          />
        </Field>
      </div>
      <AvisoAtualizar q={h} />
      <CorpoDaLista
        q={h}
        oque="o histórico importado"
      >
        <div className="table-wrap">
          <TabelaResponsiva rotulo="Histórico importado" semEnvoltorioDesktop>
          <table data-testid="gc-historico">
            <thead>
              <tr>
                <th>Tipo</th>
                <th>Número</th>
                <th>Data</th>
                <th>Pessoa</th>
                <th>Loja</th>
                <th>Situação</th>
                <th className="num">Valor</th>
              </tr>
            </thead>
            <tbody>
              {itens.length === 0 ? (
                <tr>
                  <td colSpan={7} className="muted">
                    Nada importado ainda.
                  </td>
                </tr>
              ) : (
                itens.map((r) => (
                  <tr key={r.id}>
                    <td>{TIPOS_HIST[r.tipo]}</td>
                    <td>
                      {r.numero || "—"}
                      {(r.nota_id || r.nota_compra_id) && <small className="muted gc-bloco">XML no Fiscal</small>}
                    </td>
                    <td>{r.data ? dataBR(r.data) : "—"}</td>
                    <td>{r.pessoa_nome || "—"}</td>
                    <td>{r.loja_nome || "—"}</td>
                    <td>{r.situacao || "—"}</td>
                    <td className="num">{brl(r.valor_total)}</td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
          </TabelaResponsiva>
        </div>
      </CorpoDaLista>
      {total > POR_PAGINA && (
        <div className="gc-acoes">
          <BotoesPagina pagina={pagina} total={total} tamanho={POR_PAGINA} paginar={setPagina} botaoClasse="btn ghost"
            meio={<small className="muted">Página {pagina} de {totalPaginas(total, POR_PAGINA)}</small>} />
        </div>
      )}
    </div>
  );
}
