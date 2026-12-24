import type { Schemas } from "@nitrous/api-client";
import { Camera, ClipboardText, Plus, Trash, WarningCircle } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { brl } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Paginacao } from "../../ui/Paginacao";
import { Empty, Field, Input, Select, Sheet, Spinner, Tabs, useToast } from "../../ui/ui";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { msgErroSimples } from "../../lib/erro";
import { fmtDiaHora, fmtDiaISO, hojeISO, somaDias } from "../../lib/datas";
import { useImagemProtegida } from "../../lib/imagem";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import "../campo/crm-campo.css";
import "../campo/crm-campo-f3.css";
import "./crm-campo-gestor.css";

type Campanha = Schemas["CampanhaExec"];
type Execucao = Schemas["Execucao"];
const TIPOS = [["presenca", "Presença (presente ou ausente)"], ["preco", "Preço"], ["numero", "Número"], ["escolha", "Escolha entre opções"], ["sim_nao", "Sim ou não"]] as const;
type ItemForm = { id?: string; tipo: string; texto: string; opcoes: string; obrigatorio: boolean };

/** Foto da gôndola numa janela do supervisor: baixa com a sessão (a rota exige login) e mostra como imagem. */
function FotoGondola({ exec, foto, legenda }: { exec: string; foto: string; legenda: string }) {
  const { url: src, erro } = useImagemProtegida(`/crm-campo/execucoes/${exec}/fotos/${foto}`);
  return <figure className="ex-foto-g">{src ? <img src={src} alt={legenda || "Foto da gôndola"} /> : <span className="ph" title={erro ? "Não foi possível carregar a foto" : undefined}><Camera className="ic" /></span>}</figure>;
}

function DetalheExecucao({ id, onFechar }: { id: string | null; onFechar: () => void }) {
  const q = useQuery({ queryKey: ["crm", "execucao", id], enabled: !!id, queryFn: () => api.call(api.client.GET("/crm-campo/execucoes/{id}", { params: { path: { id: id! } } })) });
  const e = q.data;
  return (
    <Sheet open={!!id} onClose={onFechar} title={e ? `${e.cliente} · ${e.campanha}` : "Execução"} footer={<button type="button" className="btn" onClick={onFechar}>Fechar</button>}>
      {estadoDaLista(q, false) === "erro" ? <ErroCarregar q={q} oque="a execução" /> : !e ? <Spinner /> : (
        <div className="op-form" data-testid="ex-detalhe">
          <span className="crm-dica">{e.vendedor} · {fmtDiaHora(e.iniciada_em)} · {e.status === "concluida" ? "concluída" : "rascunho"}</span>
          {e.fotos.length > 0 && <div className="ex-galeria">{e.fotos.map((f) => <FotoGondola key={f.id} exec={e.id} foto={f.id} legenda={f.legenda} />)}</div>}
          <ul className="crm-itens">
            {e.respostas.map((r) => (
              <li key={r.item_id}><span><b>{r.texto}</b></span>
                {r.tipo === "presenca" ? <span className={`crm-pill ${r.presenca === "ausente" ? "d" : "ok"}`}>{r.presenca === "ausente" ? "Ausente" : "Presente"}</span> : r.tipo === "preco" ? <b className="num">{brl(r.valor_num ?? "0")}</b> : r.tipo === "numero" ? <b className="num">{r.valor_num}</b> : <b>{r.valor_texto === "sim" ? "Sim" : r.valor_texto === "nao" ? "Não" : r.valor_texto}</b>}
              </li>
            ))}
          </ul>
          {e.nota && <p className="crm-nota">{e.nota}</p>}
        </div>
      )}
    </Sheet>
  );
}

function Resultados() {
  const vends = useFuncionariosOpcoes();
  const [vend, setVend] = useState("");
  const [de, setDe] = useState(somaDias(hojeISO(), -30));
  const [ate, setAte] = useState(hojeISO());
  const [soRuptura, setSoRuptura] = useState(false);
  const [page, setPage] = useState(1);
  const [ver, setVer] = useState<string | null>(null);
  const resumo = useQuery({ queryKey: ["crm", "exec-resumo", vend, de, ate], queryFn: () => api.call(api.client.GET("/crm-campo/execucoes/resumo", { params: { query: { de, ate, vendedor_id: vend || undefined } } })) });
  const lista = useQuery({ queryKey: ["crm", "exec-lista", vend, de, ate, soRuptura, page], queryFn: () => api.call(api.client.GET("/crm-campo/execucoes", { params: { query: { de, ate, vendedor_id: vend || undefined, com_ruptura: soRuptura || undefined, page, per_page: 20 } } })) });
  const k = resumo.data;
  return (
    <div className="crm-g-corpo" data-testid="crm-exec-resultados">
      <div className="toolbar">
        <Field label="Vendedor"><Select value={vend} onChange={(e) => { setVend(e.target.value); setPage(1); }} options={vends.data ?? []} placeholder="Todos os vendedores" aria-label="Vendedor da execução" /></Field>
        <Field label="De"><Input kind="data" type="date" value={de} max={ate} onChange={(e) => { e.target.value && setDe(e.target.value); setPage(1); }} aria-label="Período de" /></Field>
        <Field label="Até"><Input kind="data" type="date" value={ate} min={de} max={hojeISO()} onChange={(e) => { e.target.value && setAte(e.target.value); setPage(1); }} aria-label="Período até" /></Field>
        <label className="ex-chk-f"><input type="checkbox" checked={soRuptura} onChange={(e) => { setSoRuptura(e.target.checked); setPage(1); }} />Só com ruptura</label>
      </div>
      <ErroApoio consultas={[[vends, "os vendedores"]]} />
      {estadoDaLista(resumo, false) === "erro" ? <ErroCarregar q={resumo} oque="o resumo da execução" /> : !k ? <Spinner /> : (
        <>
          <div className="stats op-kpis">
            <div className="stat"><div className="l">Execuções concluídas</div><div className="v num" data-testid="ex-kpi-concluidas">{k.concluidas}</div><span className="crm-dica">{k.rascunhos} em rascunho · {k.fotos} fotos</span></div>
            <div className="stat"><div className="l">Com ruptura</div><div className="v num" style={k.com_ruptura > 0 ? { color: "var(--danger)" } : undefined} data-testid="ex-kpi-ruptura">{k.com_ruptura}</div><span className="crm-dica">pelo menos um item ausente</span></div>
          </div>
          <div className="crm-g-duas">
            <div className="card pn-card"><h3>Rupturas por item<small>clientes com o item ausente na última execução do período</small></h3>
              {k.rupturas.length === 0 ? <p className="crm-vazio">Nenhuma ruptura no período.</p> : <ul className="crm-itens" data-testid="ex-rupturas">{k.rupturas.map((r) => <li key={r.texto}><span><b>{r.texto}</b></span><b className="num">{r.clientes} {r.clientes === 1 ? "cliente" : "clientes"}</b></li>)}</ul>}
            </div>
            <div className="card pn-card"><h3>Preço do concorrente<small>média, menor e maior preço coletados</small></h3>
              {k.precos.length === 0 ? <p className="crm-vazio">Nenhum preço coletado no período.</p> : <ul className="crm-itens" data-testid="ex-precos">{k.precos.map((p) => <li key={p.texto}><span><b>{p.texto}</b><small>{p.coletas} {p.coletas === 1 ? "coleta" : "coletas"} · de {brl(p.min)} a {brl(p.max)}</small></span><b className="num">{brl(p.media)}</b></li>)}</ul>}
            </div>
          </div>
        </>
      )}
      <div className="card pn-card">
        <h3>Execuções<small>{lista.data ? `${lista.data.total} no período` : ""}</small></h3>
        <CorpoDaLista q={lista} oque="as execuções" vazio={(lista.data?.items ?? []).length === 0 ? <Empty icon={<ClipboardText className="ic lg" />} title="Nenhuma execução no período" text="O vendedor preenche a execução na visita, no Modo vendedor." /> : null}>{() => (
          <>
            <TabelaResponsiva rotulo="Execuções no ponto de venda" className="table-wrap"><table data-testid="ex-tabela">
              <thead><tr><th>Quando</th><th>Cliente</th><th>Vendedor</th><th>Campanha</th><th>Situação</th></tr></thead>
              <tbody>
                {(lista.data?.items ?? []).map((x: Execucao) => (
                  <tr key={x.id} data-testid="ex-linha" style={{ cursor: "pointer" }} {...linhaClicavel(() => setVer(x.id))}>
                    <td>{fmtDiaHora(x.iniciada_em)}</td><td><b>{x.cliente}</b></td><td>{x.vendedor}</td><td>{x.campanha}</td>
                    <td>{x.status === "rascunho" ? <span className="crm-pill w">Rascunho</span> : x.ausentes > 0 ? <span className="crm-pill d">{x.ausentes} {x.ausentes === 1 ? "ausente" : "ausentes"}</span> : <span className="crm-pill ok">Em dia</span>}{x.fotos_qtd > 0 && <span className="crm-dica"> · {x.fotos_qtd} {x.fotos_qtd === 1 ? "foto" : "fotos"}</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table></TabelaResponsiva>
            <Paginacao pagina={page} total={lista.data?.total ?? 0} tamanho={20} paginar={setPage} />
          </>
        )}</CorpoDaLista>
      </div>
      <DetalheExecucao id={ver} onFechar={() => setVer(null)} />
    </div>
  );
}

function CampanhaSheet({ camp, aberto, onFechar }: { camp: Campanha | null; aberto: boolean; onFechar: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [nome, setNome] = useState("");
  const [ativa, setAtiva] = useState(true);
  const [inicio, setInicio] = useState("");
  const [fim, setFim] = useState("");
  const [itens, setItens] = useState<ItemForm[]>([]);
  useEffect(() => {
    if (!aberto) return;
    setNome(camp?.nome ?? "");
    setAtiva(camp?.ativa ?? true);
    setInicio(camp?.inicio ?? "");
    setFim(camp?.fim ?? "");
    setItens(camp ? camp.itens.map((i) => ({ id: i.id, tipo: i.tipo, texto: i.texto, opcoes: i.opcoes.join(", "), obrigatorio: i.obrigatorio })) : [{ tipo: "presenca", texto: "", opcoes: "", obrigatorio: false }]);
  }, [aberto, camp]);
  const muda = (n: number, p: Partial<ItemForm>) => setItens((l) => l.map((x, i) => (i === n ? { ...x, ...p } : x)));
  const salvar = useMutation({
    mutationFn: () => {
      const body = { nome, ativa, inicio: inicio || (camp ? "" : undefined), fim: fim || (camp ? "" : undefined), itens: itens.filter((i) => i.texto.trim()).map((i) => ({ id: i.id, tipo: i.tipo as "presenca", texto: i.texto.trim(), obrigatorio: i.obrigatorio, opcoes: i.tipo === "escolha" ? i.opcoes.split(",").map((o) => o.trim()).filter(Boolean) : undefined })) };
      return camp ? api.call(api.client.PUT("/crm-campo/execucao/campanhas/{id}", { params: { path: { id: camp.id } }, body })) : api.call(api.client.POST("/crm-campo/execucao/campanhas", { body }));
    },
    onSuccess: () => { toast("Campanha salva"); void qc.invalidateQueries({ queryKey: ["crm"] }); onFechar(); },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const apagar = useMutation({
    mutationFn: () => api.call(api.client.DELETE("/crm-campo/execucao/campanhas/{id}", { params: { path: { id: camp!.id } } })),
    onSuccess: () => { toast("Campanha apagada"); void qc.invalidateQueries({ queryKey: ["crm"] }); onFechar(); },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  return (
    <Sheet open={aberto} wide onClose={onFechar} title={camp ? "Editar campanha" : "Nova campanha"}
      footer={<>{camp && <button type="button" className="btn danger" onClick={() => apagar.mutate()} data-testid="camp-apagar"><Trash className="ic" />Apagar</button>}<button type="button" className="btn" onClick={onFechar}>Cancelar</button><button type="button" className="btn primary" disabled={!nome.trim() || salvar.isPending} onClick={() => salvar.mutate()} data-testid="camp-salvar">Salvar</button></>}>
      <div className="op-form" data-testid="camp-form">
        <Field label="Nome da campanha" req><Input value={nome} maxLength={60} onChange={(e) => setNome(e.target.value)} placeholder="Ex.: Campanha de café" data-testid="camp-nome" /></Field>
        <div className="op-duo">
          <Field label="Início"><Input kind="data" type="date" value={inicio} onChange={(e) => setInicio(e.target.value)} /></Field>
          <Field label="Fim"><Input kind="data" type="date" value={fim} onChange={(e) => setFim(e.target.value)} /></Field>
        </div>
        <label className="ex-chk-f"><input type="checkbox" checked={ativa} onChange={(e) => setAtiva(e.target.checked)} />Campanha ativa (aparece para os vendedores no período)</label>
        <div className="cp-lab"><span>Checklist e pesquisa</span><span className="crm-dica">{itens.length} {itens.length === 1 ? "item" : "itens"}</span></div>
        {itens.map((i, n) => (
          <div className="camp-item" key={i.id ?? n} data-testid="camp-item">
            <Select aria-label="Tipo do item" value={i.tipo} onChange={(e) => muda(n, { tipo: e.target.value })} options={TIPOS.map(([v, r]) => ({ value: v, label: r }))} />
            <Input aria-label="Texto do item" value={i.texto} maxLength={160} placeholder="Ex.: Ponta de gôndola da campanha" onChange={(e) => muda(n, { texto: e.target.value })} data-testid="camp-item-texto" />
            {i.tipo === "escolha" && <Input aria-label="Opções separadas por vírgula" value={i.opcoes} placeholder="Opções, separadas por vírgula" onChange={(e) => muda(n, { opcoes: e.target.value })} />}
            <label className="ex-chk-f"><input type="checkbox" checked={i.obrigatorio} onChange={(e) => muda(n, { obrigatorio: e.target.checked })} />Obrigatório</label>
            <button type="button" className="btn" aria-label={`Remover o item ${n + 1}`} onClick={() => setItens((l) => l.filter((_, x) => x !== n))}><Trash className="ic" /></button>
          </div>
        ))}
        <button type="button" className="addv" onClick={() => setItens((l) => [...l, { tipo: "presenca", texto: "", opcoes: "", obrigatorio: false }])} data-testid="camp-add-item"><Plus className="ic plus" />Adicionar item</button>
        <p className="crm-dica"><WarningCircle className="ic" /> «Ausente» num item de presença vira ruptura no painel. Item que já foi respondido e sai da lista só é desativado: as respostas antigas continuam.</p>
      </div>
    </Sheet>
  );
}

function Campanhas() {
  const can = useCan();
  const q = useQuery({ queryKey: ["crm", "exec-campanhas"], queryFn: () => api.call(api.client.GET("/crm-campo/execucao/campanhas", { params: { query: {} } })) });
  const [edit, setEdit] = useState<Campanha | null>(null);
  const [novo, setNovo] = useState(false);
  const podeEditar = can("rotas.editar");
  return (
    <div className="crm-g-corpo" data-testid="crm-exec-campanhas">
      <div className="toolbar">
        {podeEditar && <button type="button" className="btn primary" onClick={() => setNovo(true)} data-testid="camp-nova"><Plus className="ic plus" />Nova campanha</button>}
      </div>
      <p className="crm-dica">O checklist e as perguntas são montados aqui, por campanha. O vendedor preenche na visita (no Modo vendedor, pela rota), mesmo sem sinal.</p>
      <CorpoDaLista q={q} oque="as campanhas" vazio={(q.data ?? []).length === 0 ? <Empty icon={<ClipboardText className="ic lg" />} title="Nenhuma campanha" text="Crie a primeira campanha de execução com o checklist de presença e a pesquisa rápida." /> : null}>{() => (
        <div className="camp-lista">
          {(q.data ?? []).map((c) => (
            <button type="button" key={c.id} className="card camp-card" onClick={() => podeEditar && setEdit(c)} disabled={!podeEditar} data-testid="camp-card">
              <b>{c.nome}</b>
              <span className="crm-dica">{c.itens.length} {c.itens.length === 1 ? "item" : "itens"}{c.inicio || c.fim ? ` · ${c.inicio ? `de ${fmtDiaISO(c.inicio)}` : ""}${c.fim ? ` até ${fmtDiaISO(c.fim)}` : ""}` : ""}</span>
              <span className={`crm-pill ${c.vigente ? "ok" : "w"}`}>{c.vigente ? "Vigente" : c.ativa ? "Fora do período" : "Inativa"}</span>
            </button>
          ))}
        </div>
      )}</CorpoDaLista>
      <CampanhaSheet camp={edit} aberto={novo || !!edit} onFechar={() => { setNovo(false); setEdit(null); }} />
    </div>
  );
}

/** Vendas › CRM de campo › Execução no PDV: o que o supervisor lê (rupturas, preço do concorrente, fotos) e as campanhas (checklist e pesquisa). */
export function ExecucaoTab() {
  const [aba, setAba] = useState<"resultados" | "campanhas">("resultados");
  return (
    <div data-testid="crm-execucao">
      <Tabs items={[{ value: "resultados" as const, label: "Resultados" }, { value: "campanhas" as const, label: "Campanhas" }]} value={aba} onChange={setAba} />
      {aba === "resultados" ? <Resultados /> : <Campanhas />}
    </div>
  );
}
