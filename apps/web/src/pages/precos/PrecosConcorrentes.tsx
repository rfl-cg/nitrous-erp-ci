import { msgErroSimples } from "../../lib/erro";
import "./precos.css";
import { type Schemas } from "@nitrous/api-client";
import { Sparkle, Trash, UploadSimple, Gauge } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useState } from "react";
import { EstadoDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { useModoUI } from "../../shell/modo-ui";
import { api, useCan } from "../../lib/session";
import { TabelaResponsiva, type ColunaResponsiva } from "../../ui/ListaCartoes";
import { Empty, Field, Input, Modal, Sheet, Spinner, Tabs, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { CelulaAbrir } from "../../ui/LinkLinha";
import { ItensTabs } from "../itens/comum";
import { CelulaProduto } from "../../ui/LinhaProduto";
import { CaixaGasto, EnviarEncarte, SeletorItem, useGastoIA } from "./EnviarEncarte";
import { RankingItem } from "./RankingItem";
import { brlCentavos, centavosDe, diaMes, difPct, usd } from "./util";
import { fmtDiaHora } from "../../lib/datas";
import { numeroPlano } from "../../lib/numeros";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";

export type Aba = "produtos" | "envios";
const PrecosConcorrentesCelular = lazy(() => import("./PrecosConcorrentesCelular"));
type Envio = Schemas["MonitorEnvioResumo"];

const COLUNAS_PRODUTOS: ColunaResponsiva[] = [
  { id: "produto", label: "Produto", prioridade: 1, principal: true },
  { id: "nosso", label: "Nosso preço", prioridade: 1 },
  { id: "menor", label: "Menor preço concorrente", prioridade: 1 },
  { id: "onde", label: "Local", prioridade: 2 },
  { id: "dif", label: "Diferença", prioridade: 1 },
  { id: "quando", label: "Data", prioridade: 3 },
];
const COLUNAS_SEM: ColunaResponsiva[] = [
  { id: "emp", label: "Concorrente", prioridade: 2 },
  { id: "produto", label: "Produto do concorrente", prioridade: 1, principal: true },
  { id: "preco", label: "Último preço", prioridade: 1 },
  { id: "quando", label: "Data", prioridade: 3 },
  { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
];
const COLUNAS_ENVIOS: ColunaResponsiva[] = [
  { id: "quando", label: "Data", prioridade: 1, principal: true },
  { id: "emp", label: "Concorrente", prioridade: 1 },
  { id: "tipo", label: "Tipo", prioridade: 2 },
  { id: "quem", label: "Remetente", prioridade: 3 },
  { id: "lidos", label: "Lidos", prioridade: 2 },
  { id: "grav", label: "Registrados", prioridade: 1 },
  { id: "ia", label: "IA", prioridade: 2 },
  { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
];

const quando = (iso: string) => fmtDiaHora(iso);
const TIPOS: Record<string, string> = { foto: "Foto", pdf: "PDF", print: "Print", texto: "Texto colado", manual: "Manual" };
const STATUS: Record<string, string> = { rascunho: "Aberto", lido: "Aguardando conferência", gravado: "Registrado", descartado: "Descartado" };

/** A busca, os filtros e as janelas da aba «Produtos», guardados na tela (sobrevivem à troca de largura). */
function useFiltrosDosPrecos() {
  const [busca, setBusca] = useEstadoDaTela("pc-busca", "");
  const [maisCaros, setMaisCaros] = useEstadoDaTela("pc-maiores", false);
  const [sem, setSem] = useEstadoDaTela("pc-sem", false);
  const [aberto, setAberto] = useEstadoDaTela<{ id: string; nome: string } | null>("pc-ranking", null);
  const [ligando, setLigando] = useEstadoDaTela<string | null>("pc-vinculo", null);
  return { busca, setBusca, maisCaros, setMaisCaros, sem, setSem, aberto, setAberto, ligando, setLigando };
}

export function useConcorrentes() {
  const qc = useQueryClient();
  const toast = useToast();
  const filtros = useFiltrosDosPrecos();
  const { busca, maisCaros, sem } = filtros;
  // erro-silencioso: o erro aparece nas vistas, em AvisosDosPrecos
  const cmp = useQuery({
    queryKey: ["precos", "itens", busca, maisCaros],
    enabled: !sem,
    placeholderData: keepPreviousData,
    queryFn: () => api.call(api.client.GET("/precos-concorrentes/itens", { params: { query: { busca: busca || undefined, mais_caros: maisCaros || undefined, per_page: 100 } } })),
  });
  // erro-silencioso: o erro aparece nas vistas, em AvisosDosPrecos
  const semLig = useQuery({
    queryKey: ["precos", "sem-ligacao", busca],
    enabled: sem,
    placeholderData: keepPreviousData,
    queryFn: () => api.call(api.client.GET("/precos-concorrentes/sem-ligacao", { params: { query: { busca: busca || undefined, per_page: 100 } } })),
  });
  async function ligar(produtoId: string, itemId: string | null) {
    try {
      await api.call(api.client.PUT("/precos-concorrentes/produtos/{id}/item", { params: { path: { id: produtoId } }, body: itemId ? { item_id: itemId } : {} }));
      await qc.invalidateQueries({ queryKey: ["precos"] });
      toast("Produto vinculado.");
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível vincular o produto."), "erro");
    }
  }
  const q = sem ? semLig : cmp;
  return { ...filtros, cmp, semLig, q, ligar };
}

export type Concorrentes = ReturnType<typeof useConcorrentes>;

/** O erro, o carregamento e o aviso de atualização da consulta que está na tela. */
export function AvisosDosPrecos({ st }: { st: Concorrentes }) {
  const { sem, semLig, cmp, q } = st;
  return (
    <>
      {/* a consulta ativa é `cmp` ou `semLig` conforme o chip; cada uma é tratada pelo nome (a guarda não segue o apelido `q`) */}
      {sem ? <AvisoAtualizar q={semLig} /> : <AvisoAtualizar q={cmp} />}
      {q.isPending && <Spinner />}
      {estadoDaLista(q, false) === "erro" && (sem ? <ErroCarregar q={semLig} oque="os produtos sem vínculo" /> : <ErroCarregar q={cmp} oque="os preços dos concorrentes" />)}
    </>
  );
}

export function VaziosDosPrecos({ st }: { st: Concorrentes }) {
  const { sem, semLig, cmp, maisCaros, busca } = st;
  if (sem) return semLig.data?.items.length === 0 ? <Empty title="Todos os produtos estão vinculados" text="Quando um encarte trouxer um produto novo, ele aparece aqui para vinculação ao cadastro." /> : null;
  if (cmp.data?.items.length !== 0) return null;
  const filtrado = maisCaros || !!busca;
  return <Empty title={filtrado ? "Nada encontrado" : "Nenhum preço de concorrente ainda"} text={filtrado ? "Limpe o filtro para ver todos." : "Envie um encarte, ou lance preços manualmente, e vincule os produtos aos do cadastro."} />;
}

/** O ranking do produto tocado e a escolha do produto para vincular. */
export function FolhasDosPrecos({ st }: { st: Concorrentes }) {
  const { aberto, setAberto, ligando, setLigando, ligar } = st;
  return (
    <>
      <Sheet open={!!aberto} onClose={() => setAberto(null)} title={aberto?.nome ?? ""} wide>{aberto && <RankingItem itemId={aberto.id} />}</Sheet>
      <SeletorItem aberto={ligando !== null} onFechar={() => setLigando(null)} onEscolher={(it) => { const id = ligando; setLigando(null); if (id && it) void ligar(id, it.id); }} />
    </>
  );
}

function AbaProdutos({ podeEditar }: { podeEditar: boolean }) {
  const st = useConcorrentes();
  const { busca, setBusca, maisCaros, setMaisCaros, sem, setSem, setAberto, setLigando, cmp, semLig } = st;
  return (
    <>
      <div className="toolbar">
        <CampoBusca
          valor={busca} aoMudar={setBusca} rotulo="Buscar produto" data-testid="precos-busca" placeholder="Produto"
          sugestoes={sem ? undefined : {
            buscar: async (t, signal) => (await api.call(api.client.GET("/precos-concorrentes/itens", { params: { query: { busca: t, mais_caros: maisCaros || undefined, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (i) => ({ titulo: i.item, foto: i.foto_id ?? null }),
            abrir: (i) => setAberto({ id: i.item_id, nome: i.item }),
          }}
        />
        <button type="button" className={`chip ${maisCaros && !sem ? "on" : ""}`} aria-pressed={maisCaros && !sem} disabled={sem} onClick={() => setMaisCaros((v) => !v)}>Apenas onde nosso preço é maior</button>
        <button type="button" className={`chip ${sem ? "on" : ""}`} aria-pressed={sem} onClick={() => setSem((v) => !v)} data-testid="precos-sem-ligacao">Sem produto vinculado</button>
        <span className="grow" />
        {!sem && cmp.data && <span className="muted" style={{ fontSize: 12.5 }}>{cmp.data.empresas} concorrentes · {cmp.data.precos_mes} preços neste mês</span>}
      </div>
      <AvisosDosPrecos st={st} />
      <VaziosDosPrecos st={st} />
      {!sem && !!cmp.data?.items.length && (
          <TabelaResponsiva rotulo="Preços dos concorrentes" colunas={COLUNAS_PRODUTOS} className="card tcard tscroll">
            <table className="t pc-fotos" data-testid="precos-tabela">
              <thead><tr><th>Produto</th><th className="r">Nosso preço</th><th className="r">Menor preço concorrente</th><th>Local</th><th className="r">Diferença</th><th>Data</th></tr></thead>
              <tbody>
                {cmp.data.items.map((i) => (
                  <tr key={i.item_id} className="pc-linha-clic" {...linhaClicavel(() => setAberto({ id: i.item_id, nome: i.item }))}>
                    <td><CelulaProduto foto={i.foto_id}><CelulaAbrir aoAbrir={() => setAberto({ id: i.item_id, nome: i.item })}><b>{i.item}</b></CelulaAbrir></CelulaProduto></td>
                    <td className="r num">{brlCentavos(i.nosso_preco_centavos)}</td>
                    <td className="r num">{brlCentavos(i.menor_centavos)}</td>
                    <td>{i.onde}</td>
                    <td className="r"><span className={`pc-dif num ${(i.diferenca_bp ?? 0) > 0 ? "mais" : (i.diferenca_bp ?? 0) < 0 ? "menos" : ""}`}>{difPct(i.diferenca_bp)}</span></td>
                    <td className="num muted">{diaMes(i.quando)}{i.vencido ? " · vencido" : ""}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
      )}
      {sem && !!semLig.data?.items.length && (
          <TabelaResponsiva rotulo="Sem produto vinculado" colunas={COLUNAS_SEM} className="card tcard tscroll">
            <table className="t pc-fotos">
              <thead><tr><th>Concorrente</th><th>Produto do concorrente</th><th className="r">Último preço</th><th>Data</th><ThAcoes /></tr></thead>
              <tbody>
                {semLig.data.items.map((p) => (
                  <tr key={p.id}>
                    <td>{p.empresa}</td>
                    <td><CelulaProduto><b>{p.nome}</b></CelulaProduto></td>
                    <td className="r num">{brlCentavos(p.preco_centavos)}</td>
                    <td className="num muted">{diaMes(p.observado_em)}</td>
                    <td className="r">{podeEditar && <button type="button" className="btn" onClick={() => setLigando(p.id)}>Vincular a um produto…</button>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
      )}
      <FolhasDosPrecos st={st} />
    </>
  );
}

export function AbaEnvios({ podeExcluir }: { podeExcluir: boolean }) {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const envios = useQuery({ queryKey: ["precos", "envios"], queryFn: () => api.call(api.client.GET("/precos-concorrentes/envios", { params: { query: { per_page: 100 } } })) });
  const { data, isPending } = envios;
  async function excluir(e: Envio) {
    if (!(await confirm("Excluir este envio?", e.status === "gravado" ? "Os preços registrados por ele são removidos do ranking." : "O envio é removido da lista.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/precos-concorrentes/envios/{id}", { params: { path: { id: e.id } } }));
      await qc.invalidateQueries({ queryKey: ["precos"] });
      toast("Envio excluído.");
    } catch (err) {
      toast(msgErroSimples(err, "Não foi possível excluir."), "erro");
    }
  }
  if (isPending) return <Spinner />;
  if (!data) return estadoDaLista(envios, false) === "erro" ? <ErroCarregar q={envios} oque="os envios" /> : null;
  return (
    <>
      <AvisoAtualizar q={envios} />
      <div className="pc-kpis">
        {[["Envios no mês", String(data.envios_mes)], ["Preços registrados", String(data.precos_mes)], ["Descartados na conferência", String(data.descartados_mes)], ["IA no mês", usd(data.gasto_mes_microusd)]].map(([l, v]) => (
          <div key={l}><div className="kl">{l}</div><div className="kv num">{v}</div></div>
        ))}
      </div>
      {data.items.length === 0 ? (
        <Empty title="Nenhum envio ainda" text="Os encartes enviados aparecem aqui, com o que a IA leu, o que foi registrado e o custo." />
      ) : (
        <TabelaResponsiva rotulo="Envios" colunas={COLUNAS_ENVIOS} className="card tcard tscroll">
          <table className="t" data-testid="precos-envios">
            <thead><tr><th>Data</th><th>Concorrente</th><th>Tipo</th><th>Remetente</th><th className="r">Lidos</th><th className="r">Registrados</th><th className="r">IA</th><ThAcoes /></tr></thead>
            <tbody>
              {data.items.map((e) => (
                <tr key={e.id}>
                  <td className="num">{quando(e.criado_em)}{e.status !== "gravado" && <small className="muted" style={{ display: "block" }}>{STATUS[e.status]}</small>}</td>
                  <td>{e.empresa}</td>
                  <td>{e.tipo === "manual" ? TIPOS.manual : <span className="pc-ia-tag"><Sparkle size={12} />{TIPOS[e.tipo]}{e.paginas > 0 ? ` · ${e.paginas} ${e.paginas === 1 ? "página" : "páginas"}` : ""}</span>}</td>
                  <td>{e.criado_por_nome || "—"}</td>
                  <td className="r num">{e.linhas_lidas}</td>
                  <td className="r num">{e.linhas_gravadas}</td>
                  <td className="r num">{e.custo_microusd > 0 ? usd(e.custo_microusd) : "—"}</td>
                  <td className="r">{podeExcluir && <button type="button" className="icon-btn" aria-label="Excluir envio" onClick={() => void excluir(e)}><Trash className="ic" /></button>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      )}
      {node}
    </>
  );
}

function TetoModal({ aberto, onFechar }: { aberto: boolean; onFechar: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const gasto = useGastoIA(aberto);
  const data = gasto.data;
  // sem isto a falha abria o teto em branco, e «Salvar» gravava zero, que desliga a leitura por IA (TD-ERRO-LISTAS-e)
  const falhou = estadoDaLista(gasto, false) === "erro";
  const [txt, setTxt] = useState<string | null>(null);
  const valor = txt ?? (data ? numeroPlano(data.teto_diario_microusd / 1_000_000, 2) : "");
  const micro = Math.round(centavosDe(valor) * 10_000);
  async function salvar() {
    try {
      await api.call(api.client.PUT("/precos-concorrentes/gasto/teto", { body: { teto_diario_microusd: micro } }));
      await qc.invalidateQueries({ queryKey: ["precos-gasto"] });
      toast("Teto diário salvo.");
      setTxt(null);
      onFechar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível salvar."), "erro");
    }
  }
  return (
    <Modal open={aberto} onClose={onFechar} title="Teto diário de gasto de IA" footer={<><button type="button" className="btn" onClick={onFechar}>Cancelar</button><button type="button" className="btn primary" disabled={falhou || !Number.isFinite(micro) || micro < 0} onClick={() => void salvar()} data-testid="precos-teto-salvar">Salvar</button></>}>
      <div className="pc">
        <p className="muted" style={{ margin: 0, fontSize: 13 }}>Quando o gasto do dia com a leitura de encartes atinge este valor, a leitura automática é suspensa até o dia seguinte e os preços são lançados manualmente. Zero desativa a leitura por IA.</p>
        {falhou ? <ErroCarregar q={gasto} oque="o teto de IA" /> : <>
        <Field label="Teto por dia (US$)"><Input kind="moeda" value={valor} onChange={(e) => setTxt(e.target.value)} data-testid="precos-teto-valor" /></Field>
        <CaixaGasto ocultarDica />
        </>}
      </div>
    </Modal>
  );
}

/** As abas da tela. Trocar de aba devolve o estado inicial à «Produtos», sem remontar o cabeçalho nem as próprias abas. */
function AbasDosPrecos({ aba, aoTrocar, className }: { aba: Aba; aoTrocar: (a: Aba) => void; className: string }) {
  const f = useFiltrosDosPrecos();
  return (
    <Tabs
      className={className}
      items={[{ value: "produtos" as Aba, label: "Produtos" }, { value: "envios" as Aba, label: "Envios" }]}
      value={aba}
      onChange={(nova) => {
        if (nova === aba) return;
        f.setBusca("");
        f.setMaisCaros(false);
        f.setSem(false);
        f.setAberto(null);
        f.setLigando(null);
        aoTrocar(nova);
      }}
    />
  );
}

/** Cadastros › Preços dos concorrentes (LX-09): nosso preço contra o menor lá fora, envios e gasto de IA. */
export function PrecosConcorrentes() {
  const can = useCan();
  const [aba, setAba] = useState<Aba>("produtos");
  const [enviar, setEnviar] = useState(false);
  const [teto, setTeto] = useState(false);
  const celular = useModoUI() === "celular";
  const abas = <AbasDosPrecos aba={aba} aoTrocar={setAba} className={celular ? "cel-partes" : "reveal"} />;
  const conteudo = celular ? (
    <Suspense fallback={<Spinner />}>
      <PrecosConcorrentesCelular aba={aba} abas={abas} aoTeto={() => setTeto(true)} aoEnviar={() => setEnviar(true)} />
    </Suspense>
  ) : (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Cadastros</div>
          <h1>Preços dos concorrentes</h1>
        </div>
        <div className="actions">
          {can("precos.concorrentes.config") && <button type="button" className="btn ghost" onClick={() => setTeto(true)} data-testid="precos-teto"><Gauge className="ic" />Teto de IA</button>}
          {can("precos.concorrentes.criar") && <button type="button" className="btn primary" onClick={() => setEnviar(true)} data-testid="precos-enviar"><UploadSimple className="ic" />Enviar encarte</button>}
        </div>
      </div>
      <ItensTabs />
      {abas}
      {aba === "produtos" ? <AbaProdutos podeEditar={can("precos.concorrentes.editar")} /> : <AbaEnvios podeExcluir={can("precos.concorrentes.excluir")} />}
    </>
  );
  return (
    <>
      {/* acima das duas vistas: o que foi buscado e filtrado sobrevive ao aparelho girado */}
      <EstadoDaTela>{conteudo}</EstadoDaTela>
      <Modal open={enviar} onClose={() => setEnviar(false)} title="Enviar encarte" wide>
        {enviar && <EnviarEncarte onConcluido={() => setEnviar(false)} />}
      </Modal>
      <TetoModal aberto={teto} onFechar={() => setTeto(false)} />
    </>
  );
}
