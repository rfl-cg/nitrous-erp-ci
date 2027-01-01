import { Briefcase, DownloadSimple, GearSix, Info, ListChecks, Plus, Trash } from "@phosphor-icons/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Fragment, useState } from "react";
import { brl, iniciais } from "../../lib/format";
import { useCan } from "../../lib/session";
import { Empty, Field, Input, Sheet, Spinner, useToast } from "../../ui/ui";
import { api } from "../../lib/session";
import { useExportacao } from "../../ui/useExportacao";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { ErroApoio } from "../../ui/ErroCarregar";
import { CamposExtras } from "../cadastros/Auxiliares";
import { CartaoOport } from "../campo/Oportunidades";
import { FiltroCampoExtra, paresCampo, useCamposExtras, type FiltroCampo } from "../cadastros/FiltroCampoExtra";
import { useEtapasOport, useOportunidades, useResumoOport, type EtapaOport, type Oport } from "../campo/crm-oport";
import { OportunidadeFormSheet, useMoverOport } from "../campo/OportSheets";
import { useArrastar } from "./quadro-arrastar";
import { msgErroSimples } from "../../lib/erro";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import "../campo/crm-campo.css";
import "../campo/crm-campo-f3.css";
import "./crm-campo-gestor.css";
import { SelectBusca } from "../../ui/SelectBusca";

const COR: Record<string, string> = { info: "var(--info)", warning: "var(--warning)", success: "var(--success)", danger: "var(--danger)", neutral: "var(--text-3)", accent: "var(--accent)" };

/** Configurar etapas: renomear, cor, chance padrão e ordem das etapas abertas; criar e apagar etapas abertas. «Ganho» e «Perdido» só se renomeiam. */
function EtapasSheet({ aberto, onFechar }: { aberto: boolean; onFechar: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const etapas = useEtapasOport();
  const [nova, setNova] = useState("");
  const inv = () => void qc.invalidateQueries({ queryKey: ["crm", "oport"] });
  const criar = useMutation({ mutationFn: () => api.call(api.client.POST("/crm-campo/oportunidade-etapas", { body: { nome: nova.trim() } })), onSuccess: () => { setNova(""); inv(); toast("Etapa criada"); }, onError: (e) => toast(msgErroSimples(e), "erro") });
  const [exig, setExig] = useState<string | null>(null);
  // erro-silencioso: só a lista de campos que a etapa pode exigir; sem ela a lista de etapas e as demais opções continuam
  const campos = useCamposExtras("oportunidade");
  const salvar = useMutation({
    mutationFn: (v: { e: EtapaOport; nome?: string; prob?: number; ativa?: boolean; ordem?: number; cor?: string; campos?: string[]; lista?: { id?: string; texto: string }[] }) => api.call(api.client.PUT("/crm-campo/oportunidade-etapas/{id}", { params: { path: { id: v.e.id } }, body: { nome: v.nome ?? v.e.nome, probabilidade: v.prob ?? v.e.probabilidade, ativa: v.ativa ?? v.e.ativa, ordem: v.ordem ?? v.e.ordem, cor: (v.cor ?? v.e.cor) as "info", campos_exigidos: v.campos, checklist: v.lista } })),
    onSuccess: inv, onError: (e) => { toast(msgErroSimples(e), "erro"); inv(); },
  });
  const apagar = useMutation({ mutationFn: (e: EtapaOport) => api.call(api.client.DELETE("/crm-campo/oportunidade-etapas/{id}", { params: { path: { id: e.id } } })), onSuccess: () => { inv(); toast("Etapa excluída"); }, onError: (e) => toast(msgErroSimples(e), "erro") });
  const lista = etapas.data ?? [];
  const abertas = lista.filter((e) => e.tipo === "aberta");
  return (
    <Sheet open={aberto} onClose={onFechar} title="Etapas do funil" footer={<button type="button" className="btn primary" onClick={onFechar}>Fechar</button>}>
      <div className="op-form" data-testid="op-etapas">
        <ErroApoio consultas={[[etapas, "as etapas do funil"]]} />
        <p className="crm-vazio" style={{ margin: 0 }}>As etapas aparecem como colunas do funil. A probabilidade padrão aplica-se às oportunidades que não têm a própria. «Ganho» e «Perdido» encerram o negócio e não podem ser excluídas.</p>
        {lista.map((e) => (
          <Fragment key={e.id}>
          <div className="op-etapa" data-testid="op-etapa-linha" data-tipo={e.tipo}>
            <span className="dot" style={{ background: COR[e.cor] }} aria-hidden="true" />
            <Input aria-label={`Nome da etapa ${e.nome}`} defaultValue={e.nome} maxLength={40} onBlur={(ev) => ev.target.value.trim() && ev.target.value.trim() !== e.nome && salvar.mutate({ e, nome: ev.target.value.trim() })} />
            {e.tipo === "aberta" ? <Input kind="inteiro" aria-label={`Probabilidade padrão de ${e.nome}`} defaultValue={String(e.probabilidade)} onBlur={(ev) => Number(ev.target.value) !== e.probabilidade && salvar.mutate({ e, prob: Math.min(100, Number(ev.target.value) || 0) })} /> : <span className="crm-dica">{e.tipo === "ganha" ? "Fecha ganho" : "Fecha perdido"}</span>}
            {e.tipo === "aberta" && <button type="button" className="btn" aria-label={`Subir ${e.nome}`} disabled={abertas[0]?.id === e.id} onClick={() => { const i = abertas.findIndex((x) => x.id === e.id); const ant = abertas[i - 1]; if (ant) { salvar.mutate({ e, ordem: ant.ordem }); salvar.mutate({ e: ant, ordem: e.ordem }); } }}>↑</button>}
            {e.tipo === "aberta" && <button type="button" className="btn" aria-label={`Excluir ${e.nome}`} onClick={() => apagar.mutate(e)} data-testid="op-etapa-apagar"><Trash className="ic" /></button>}
          </div>
          {e.tipo !== "perdida" && <ExigenciasEtapa key={`x-${e.id}`} e={e} campos={campos.data ?? []} aberto={exig === e.id} onAlternar={() => setExig(exig === e.id ? null : e.id)} onSalvar={(c, l) => salvar.mutate({ e, campos: c, lista: l }, { onSuccess: () => { toast("Exigências salvas"); setExig(null); } })} />}
          </Fragment>
        ))}
        <div className="op-etapa nova">
          <Input placeholder="Nova etapa (ex.: Visita técnica)" aria-label="Nome da nova etapa" value={nova} maxLength={40} onChange={(e) => setNova(e.target.value)} data-testid="op-etapa-nova" />
          <button type="button" className="btn primary" disabled={!nova.trim() || criar.isPending} onClick={() => criar.mutate()} data-testid="op-etapa-criar"><Plus className="ic plus" />Criar</button>
        </div>
      </div>
    </Sheet>
  );
}

/** O que a etapa exige para uma oportunidade entrar: campos personalizados preenchidos e itens de checklist confirmados (CRM-G15). */
function ExigenciasEtapa({ e, campos, aberto, onAlternar, onSalvar }: { e: EtapaOport; campos: { id: string; nome: string }[]; aberto: boolean; onAlternar: () => void; onSalvar: (campos: string[], lista: { id?: string; texto: string }[]) => void }) {
  const [sel, setSel] = useState<string[]>(e.campos_exigidos);
  const [txt, setTxt] = useState(e.checklist.map((i) => i.texto).join("\n"));
  const qtdC = e.campos_exigidos.length, qtdL = e.checklist.length;
  const resumo = qtdC + qtdL === 0 ? "Sem exigências" : [qtdC ? `${qtdC} ${qtdC === 1 ? "campo" : "campos"}` : "", qtdL ? `${qtdL} ${qtdL === 1 ? "item" : "itens"} de checklist` : ""].filter(Boolean).join(" · ");
  return (
    <div className="op-exig" data-testid="op-exig">
      <button type="button" className="btn" aria-expanded={aberto} onClick={onAlternar} data-testid="op-exig-abrir"><ListChecks className="ic" />Exigências de {e.nome}<small>{resumo}</small></button>
      {aberto && (
        <div className="op-exig-corpo">
          <div className="cp-lab"><span>Campos que precisam estar preenchidos</span></div>
          {campos.length === 0 ? <p className="crm-vazio">Crie campos personalizados em «Campos» para exigi-los aqui.</p> : campos.map((c) => (
            <label key={c.id} className="op-check"><input type="checkbox" checked={sel.includes(c.id)} onChange={(ev) => setSel(ev.target.checked ? [...sel, c.id] : sel.filter((x) => x !== c.id))} data-testid="op-exig-campo" /><span>{c.nome}</span></label>
          ))}
          <Field label="Checklist (um item por linha, até 20)"><textarea className="in" rows={4} value={txt} onChange={(ev) => setTxt(ev.target.value)} aria-label={`Checklist de ${e.nome}`} data-testid="op-exig-checklist" /></Field>
          <button type="button" className="btn primary" onClick={() => onSalvar(sel, txt.split("\n").map((x) => x.trim()).filter(Boolean).slice(0, 20).map((texto, n, todos) => ({ id: (e.checklist.find((i) => i.texto === texto) ?? (todos.length === e.checklist.length && !e.checklist.some((i) => i.texto === todos[n]) ? e.checklist[n] : undefined))?.id, texto })))} data-testid="op-exig-salvar">Salvar exigências</button>
        </div>
      )}
    </div>
  );
}

function Coluna({ e, itens, alvo, onPress, children }: { e: EtapaOport; itens: Oport[]; alvo: boolean; onPress: (ev: React.PointerEvent<HTMLElement>, o: Oport) => void; children: (o: Oport) => React.ReactNode }) {
  const total = itens.reduce((s, o) => s + Number(o.valor), 0);
  return (
    <section className={`op-col ${alvo ? (e.tipo === "perdida" ? "alvo perdida" : "alvo") : ""}`} data-col={e.id} aria-label={e.nome} data-testid={`op-coluna-${e.nome}`}>
      <header><span className="dot" style={{ background: COR[e.cor] }} aria-hidden="true" />{e.nome}<small className="num">{itens.length} · {brl(total)}</small></header>
      {itens.length === 0 && <p className="crm-vazio">Nenhuma oportunidade.</p>}
      {itens.map((o) => <div key={o.id} className="op-arr" onPointerDown={(ev) => onPress(ev, o)}>{children(o)}</div>)}
    </section>
  );
}

/** Vendas › CRM de campo › Oportunidades: o funil por etapa (arraste o cartão ou use «Mover para…»), com os números do alto e as etapas configuráveis. */
export function OportunidadesTab() {
  const can = useCan();
  const vends = useFuncionariosOpcoes();
  const [vend, setVend] = useState("");
  const resumo = useResumoOport(vend);
  const etapas = useEtapasOport();
  const [campoFiltro, setCampoFiltro] = useState<FiltroCampo | null>(null);
  const lista = useOportunidades(vend, undefined, paresCampo(campoFiltro));
  const [camposCfg, setCamposCfg] = useState(false);
  const { baixar, node: exportacaoNode } = useExportacao();
  const exportar = () =>
    baixar(`/crm-campo/oportunidades/exportar?formato=xlsx${vend ? `&vendedor_id=${vend}` : ""}${campoFiltro?.valor ? `&campo=${encodeURIComponent(`${campoFiltro.id}:${campoFiltro.valor}`)}` : ""}`, { falha: "Não foi possível exportar as oportunidades." });
  const [novo, setNovo] = useState(false);
  const [editar, setEditar] = useState<Oport | null>(null);
  const [mover, setMover] = useState<Oport | null>(null);
  const [cfg, setCfg] = useState(false);
  const es = (etapas.data ?? []).filter((e) => e.ativa);
  const { mover: mudar, nodes } = useMoverOport(es);
  const ganha = es.find((e) => e.tipo === "ganha");
  const arr = useArrastar<Oport>({ travado: () => "", colunaDe: (o) => o.etapa_id, aoSoltar: (o, col) => mudar(o, col) });
  const k = resumo.data;
  const itens = lista.data?.items ?? [];
  return (
    <div className="crm-g-corpo" data-testid="crm-oportunidades">
      {exportacaoNode}
      <div className="toolbar">
        <Field label="Vendedor"><SelectBusca value={vend} onChange={(e) => setVend(e.target.value)} options={vends.data ?? []} placeholder="Todos os vendedores" aria-label="Vendedor das oportunidades" data-testid="op-vendedor" /></Field>
        <button type="button" className="btn primary" onClick={() => setNovo(true)} disabled={!can("rotas.visitar|rotas.editar")} data-testid="op-nova"><Plus className="ic plus" />Nova oportunidade</button>
        <FiltroCampoExtra entidade="oportunidade" valor={campoFiltro} onChange={setCampoFiltro} />
        <button type="button" className="btn" onClick={() => void exportar()} data-testid="op-exportar"><DownloadSimple className="ic" />Exportar</button>
        {can("rotas.editar") && <button type="button" className="btn" onClick={() => setCamposCfg(true)} data-testid="op-campos-config"><ListChecks className="ic" />Campos</button>}
        {can("rotas.editar") && <button type="button" className="btn" onClick={() => setCfg(true)} data-testid="op-config"><GearSix className="ic" />Etapas</button>}
      </div>
      {k && (
        <div className="stats op-kpis" data-testid="op-kpis">
          <div className="stat"><div className="l">Em aberto</div><div className="v num" data-testid="op-kpi-aberto">{brl(k.em_aberto)}</div><span className="crm-dica">{k.em_aberto_qtd} {k.em_aberto_qtd === 1 ? "oportunidade" : "oportunidades"} · ponderado {brl(k.ponderado)}</span></div>
          <div className="stat"><div className="l">Ganho no mês</div><div className="v num">{brl(k.ganho_mes)}</div><span className="crm-dica">{k.ganho_mes_qtd} {k.ganho_mes_qtd === 1 ? "oportunidade" : "oportunidades"}</span></div>
          <div className="stat"><div className="l">Taxa de ganho (90 dias)</div><div className="v num">{k.taxa_ganho_pct}%</div><span className="crm-dica">{k.ganhas} ganhas, {k.perdidas} perdidas</span></div>
          <div className="stat"><div className="l">Próxima ação vencida</div><div className="v num" style={k.proxima_vencida > 0 ? { color: "var(--danger)" } : undefined}>{k.proxima_vencida}</div><span className="crm-dica">pedem retorno hoje</span></div>
        </div>
      )}
      <div className="crm-aviso info" role="note"><Info className="ic" /><span>Oportunidade é um <b>negócio em negociação</b> (ex.: implantar gôndola, contrato de reposição). Ela <b>não é pedido</b>: só é convertida em pedido com «Gerar pedido» no ganho.</span></div>
      <ErroApoio consultas={[[vends, "os vendedores"], [resumo, "os números do funil"], [etapas, "as etapas do funil"]]} />
      {etapas.isLoading ? <Spinner /> : (
        <CorpoDaLista q={lista} oque="as oportunidades" vazio={es.length === 0 ? <Empty icon={<Briefcase className="ic lg" />} title="Funil sem etapas" text="Crie as etapas do funil para começar." /> : null}>{() => (
        <div className="op-board" ref={arr.trilha} data-testid="op-board">
          {es.map((e) => (
            <Coluna key={e.id} e={e} itens={itens.filter((o) => o.etapa_id === e.id)} alvo={!!arr.arr && arr.alvo === e.id && e.id !== arr.arr.item.etapa_id} onPress={arr.aoPressionar}>
              {(o) => <CartaoOport o={o} onAbrir={() => !arr.soltou.current && o.etapa_tipo === "aberta" && setEditar(o)} onMover={() => setMover(o)} onGanha={() => ganha && mudar(o, ganha.id)} />}
            </Coluna>
          ))}
        </div>
      )}</CorpoDaLista>
      )}
      {arr.arr && <div ref={arr.voo} className="op-voando" style={{ width: arr.arr.w }} aria-hidden="true"><div className="op-card"><b>{arr.arr.item.titulo}</b><span className="cl">{arr.arr.item.cliente}</span><span className="vv num">{brl(arr.arr.item.valor)}</span><span className="ft"><span className="ini">{iniciais(arr.arr.item.vendedor)}</span></span></div></div>}
      <p className="crm-dica">Arraste o cartão entre as colunas (ou use «Mover para…» no teclado). Soltar em «Perdido» pede o motivo; soltar em «Ganho» oferece «Gerar pedido».</p>
      <OportunidadeFormSheet aberto={novo || !!editar} onFechar={() => { setNovo(false); setEditar(null); }} editar={editar} vendedorId={vend} />
      <Sheet open={!!mover} onClose={() => setMover(null)} title={mover ? `Mover «${mover.titulo}» para…` : "Mover para…"} footer={<button type="button" className="btn" onClick={() => setMover(null)}>Cancelar</button>}>
        <div className="op-mover" role="radiogroup" aria-label="Etapa de destino" {...radiosTeclado(true)}>
          {es.map((e) => <button type="button" role="radio" aria-checked={e.id === mover?.etapa_id} key={e.id} disabled={e.id === mover?.etapa_id} onClick={() => { const o = mover!; setMover(null); mudar(o, e.id); }} data-testid="op-mover-opcao">{e.nome}{e.tipo === "perdida" ? " (pede o motivo)" : ""}</button>)}
        </div>
      </Sheet>
      <EtapasSheet aberto={cfg} onFechar={() => setCfg(false)} />
      <Sheet open={camposCfg} onClose={() => setCamposCfg(false)} title="Campos personalizados do CRM" footer={<button type="button" className="btn primary" onClick={() => setCamposCfg(false)}>Fechar</button>}>
        <div data-testid="op-campos">
          <CamposExtras ENT={{ oportunidade: "Oportunidades", prospeccao: "Prospecção" }} permUnica="rotas.editar" texto="Campos exclusivos da sua empresa em oportunidades e prospecção. Os de cliente ficam em Cadastros › Tipos e campos extras." exemplo="Ex.: Segmento, Nº de pontos de venda, Concorrente atual." />
        </div>
      </Sheet>
      {nodes}
    </div>
  );
}
