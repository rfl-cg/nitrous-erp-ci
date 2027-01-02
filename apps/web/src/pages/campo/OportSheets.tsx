import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { somaDias, hojeISO } from "../../lib/datas";
import { useDebouncedValor } from "../../lib/debounce";
import { msgErroSimples } from "../../lib/erro";
import { digits } from "../../lib/format";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { api } from "../../lib/session";
import { ApiError } from "@nitrous/api-client";
import { Field, Input, Sheet, useToast } from "../../ui/ui";
import { parseNum, quantidadeEditavel } from "../../lib/numeros";
import { CamposExtrasInputs } from "../estoque/comum";
import { useEtapasOport, useMotivosPerda, type EtapaOport, type Oport } from "./crm-oport";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import "./crm-campo.css";
import "./crm-campo-f3.css";
import { ComMicrofone } from "../../ui/Microfone";

const maisDias = (n: number) => somaDias(hojeISO(), n);

export type ClienteOport = { id: string; nome: string };

/** Escolha de cliente da carteira por busca (a mesma da «Adicionar visita»). Para o gestor, `vendedorId` limita à carteira de um vendedor. */
function BuscaCliente({ vendedorId, onEscolher }: { vendedorId?: string; onEscolher: (c: ClienteOport) => void }) {
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q.trim(), 250);
  const lista = useQuery({
    queryKey: ["crm", "oport", "clientes", vendedorId ?? "", busca],
    enabled: busca.length >= 2,
    queryFn: () => api.call(api.client.GET("/crm-campo/roteiro/sugestoes", { params: { query: { data: hojeISO(), vendedor_id: vendedorId || undefined, q: busca } } })),
  });
  return (
    <div className="op-busca">
      <ComMicrofone aoTexto={setQ}>
        <input className="in" type="search" inputMode="search" placeholder="Buscar cliente da carteira" aria-label="Buscar cliente da carteira" value={q} onChange={(e) => setQ(e.target.value)} data-testid="op-cliente-busca" />
      </ComMicrofone>
      {busca.length >= 2 && <CorpoDaLista q={lista} oque="os clientes" vazio={(lista.data ?? []).length === 0 ? <p className="crm-vazio">Nenhum cliente na carteira com esse nome.</p> : null}>{() => (
        <ul className="op-cands">
          {(lista.data ?? []).slice(0, 8).map((s) => <li key={s.cliente_id}><button type="button" onClick={() => onEscolher({ id: s.cliente_id, nome: s.nome })} data-testid="op-cliente-opcao"><b>{s.nome}</b><small>{s.bairro}</small></button></li>)}
        </ul>
      )}</CorpoDaLista>}
    </div>
  );
}

/** Nova oportunidade (ou edição, quando `editar` vem preenchida). O cliente vem escolhido do Cliente 360 ou se busca na carteira. */
export function OportunidadeFormSheet({ aberto, onFechar, cliente, vendedorId, editar }: { aberto: boolean; onFechar: () => void; cliente?: ClienteOport | null; vendedorId?: string; editar?: Oport | null }) {
  const toast = useToast();
  const qc = useQueryClient();
  const etapas = useEtapasOport();
  const [cli, setCli] = useState<ClienteOport | null>(null);
  const [titulo, setTitulo] = useState("");
  const [valor, setValor] = useState("");
  const [etapa, setEtapa] = useState("");
  const [previsao, setPrevisao] = useState("");
  const [acao, setAcao] = useState("");
  const [acaoEm, setAcaoEm] = useState("");
  const [obs, setObs] = useState("");
  const [prob, setProb] = useState("");
  const [extras, setExtras] = useState<Record<string, unknown>>({});
  const [erros, setErros] = useState<Record<string, string>>({});
  useEffect(() => {
    if (!aberto) return;
    setCli(editar ? { id: editar.cliente_id, nome: editar.cliente } : (cliente ?? null));
    setTitulo(editar?.titulo ?? "");
    setValor(editar ? quantidadeEditavel(editar.valor) : "");
    setEtapa(editar?.etapa_id ?? "");
    setPrevisao(editar?.previsao ?? "");
    setAcao(editar?.proxima_acao ?? "");
    setAcaoEm(editar?.proxima_acao_em ?? "");
    setObs(editar?.observacoes ?? "");
    setProb(editar ? String(editar.probabilidade) : "");
    setExtras(editar?.campos_extras ?? {});
    setErros({});
  }, [aberto, editar, cliente]);
  const abertas = (etapas.data ?? []).filter((e) => e.tipo === "aberta" && e.ativa);
  const salvar = useMutation({
    mutationFn: () => {
      const body = {
        titulo, cliente_id: cli!.id, valor: valor ? String(parseNum(valor) || 0) : undefined, previsao: previsao || (editar ? "" : undefined), proxima_acao: acao, proxima_acao_em: acaoEm || (editar ? "" : undefined), observacoes: obs,
        probabilidade: prob ? Math.max(0, Math.min(100, Math.round(Number(prob)))) : undefined, campos_extras: extras,
      };
      return editar
        ? api.call(api.client.PUT("/crm-campo/oportunidades/{id}", { params: { path: { id: editar.id } }, body }))
        : api.call(api.client.POST("/crm-campo/oportunidades", { body: { ...body, etapa_id: etapa || undefined, vendedor_id: vendedorId || undefined } }));
    },
    onSuccess: () => { toast(editar ? "Oportunidade atualizada" : "Oportunidade aberta"); void qc.invalidateQueries({ queryKey: ["crm"] }); onFechar(); },
    onError: (e) => { setErros(e instanceof ApiError ? e.fields : {}); toast(msgErroSimples(e), "erro"); },
  });
  const pronto = !!cli && titulo.trim().length > 0 && !salvar.isPending;
  return (
    <Sheet open={aberto} onClose={onFechar} title={editar ? "Editar oportunidade" : "Nova oportunidade"}
      footer={<><button type="button" className="btn" onClick={onFechar}>Cancelar</button><button type="button" className="btn primary" disabled={!pronto} onClick={() => salvar.mutate()} data-testid="op-salvar">{editar ? "Salvar" : "Abrir oportunidade"}</button></>}>
      <div className="op-form" data-testid="op-form">
        <ErroOpcoes q={etapas} oque="as etapas do funil" />
        {cli ? (
          <div className="op-cli" data-testid="op-cliente"><span><b>{cli.nome}</b><small>Cliente</small></span>{!editar && !cliente && <button type="button" className="btn" onClick={() => setCli(null)}>Alterar</button>}</div>
        ) : <BuscaCliente vendedorId={vendedorId} onEscolher={setCli} />}
        <Field label="Título" req><Input value={titulo} maxLength={120} placeholder="Ex.: Implantar gôndola de café" onChange={(e) => setTitulo(e.target.value)} data-testid="op-titulo" /></Field>
        <div className="op-duo">
          <Field label="Valor esperado (R$)"><Input kind="moeda" value={valor} placeholder="0,00" onChange={(e) => setValor(e.target.value)} data-testid="op-valor" /></Field>
          <Field label="Probabilidade de fechamento (%)" hint="Vazio usa a da etapa."><Input kind="inteiro" value={prob} placeholder="Da etapa" onChange={(e) => setProb(digits(e.target.value, 3))} /></Field>
        </div>
        {!editar && (
          <Field label="Etapa">
            <select className="in" value={etapa} onChange={(e) => setEtapa(e.target.value)} aria-label="Etapa" data-testid="op-etapa">
              <option value="">{abertas[0] ? `${abertas[0].nome} (primeira)` : "Primeira etapa"}</option>
              {abertas.slice(1).map((e) => <option key={e.id} value={e.id}>{e.nome}</option>)}
            </select>
          </Field>
        )}
        <div className="op-duo">
          <Field label="Previsão de fechamento"><Input kind="data" type="date" value={previsao} onChange={(e) => setPrevisao(e.target.value)} data-testid="op-previsao" /></Field>
          <Field label="Data da próxima ação"><Input kind="data" type="date" value={acaoEm} onChange={(e) => setAcaoEm(e.target.value)} data-testid="op-acao-em" /></Field>
        </div>
        <Field label="Próxima ação"><Input value={acao} maxLength={160} placeholder="Ex.: Retornar com a proposta" onChange={(e) => setAcao(e.target.value)} data-testid="op-acao" /></Field>
        <Field label="Observações"><textarea className="in" rows={3} maxLength={1000} value={obs} onChange={(e) => setObs(e.target.value)} /></Field>
        <div className="op-extras" data-testid="op-extras"><CamposExtrasInputs entidade="oportunidade" valores={extras} onChange={setExtras} erros={erros} /></div>
      </div>
    </Sheet>
  );
}

export type CargaEtapa = { campos_extras?: Record<string, unknown>; checklist?: string[] };
const exigente = (e?: { campos_exigidos?: string[]; checklist?: unknown[] }) => !!e && ((e.campos_exigidos?.length ?? 0) > 0 || (e.checklist?.length ?? 0) > 0);

/** Etapa exigente: os campos que ela pede (vazios) e o checklist a confirmar para a oportunidade entrar. */
export function ExigenciasSheet({ oport, etapa, onFechar, onConfirmar, ocupado, erros }: { oport: Oport | null; etapa: EtapaOport | null; onFechar: () => void; onConfirmar: (c: CargaEtapa) => void; ocupado?: boolean; erros?: Record<string, string> }) {
  const [valores, setValores] = useState<Record<string, unknown>>({});
  const [feitos, setFeitos] = useState<string[]>([]);
  useReiniciarAoTrocar([oport?.id, etapa?.id], () => { if (oport && etapa) { setValores(oport.campos_extras ?? {}); setFeitos([]); } });
  if (!oport || !etapa) return <Sheet open={false} onClose={onFechar} title="Antes de mover">{null}</Sheet>;
  const lista = etapa.checklist ?? [];
  const completo = lista.every((i) => feitos.includes(i.id ?? ""));
  return (
    <Sheet open onClose={onFechar} title={`Para entrar em «${etapa.nome}»`}
      footer={<><button type="button" className="btn" onClick={onFechar}>Cancelar</button><button type="button" className="btn primary" disabled={!completo || ocupado} onClick={() => onConfirmar({ campos_extras: valores, checklist: feitos })} data-testid="op-exigencias-confirmar">Mover para {etapa.nome}</button></>}>
      <div className="op-form" data-testid="op-exigencias">
        <span className="crm-dica">{oport.titulo} · {oport.cliente}</span>
        {(etapa.campos_exigidos?.length ?? 0) > 0 && <div className="op-extras"><CamposExtrasInputs entidade="oportunidade" valores={valores} onChange={setValores} erros={erros} somente={etapa.campos_exigidos} /></div>}
        {lista.length > 0 && (
          <fieldset className="op-checklist" aria-label="Checklist da etapa">
            <legend className="cp-lab"><span>Checklist</span><span className="crm-dica">confirme todos</span></legend>
            {lista.map((i) => (
              <label key={i.id} className="op-check"><input type="checkbox" checked={feitos.includes(i.id ?? "")} onChange={(e) => setFeitos(e.target.checked ? [...feitos, i.id ?? ""] : feitos.filter((x) => x !== i.id))} data-testid="op-check-item" /><span>{i.texto}</span></label>
            ))}
            {erros?.checklist && <small className="err">{erros.checklist}</small>}
          </fieldset>
        )}
      </div>
    </Sheet>
  );
}

/** «Marcar como perdida»: o motivo (da lista dos orçamentos, ou «Outro» com observação) é obrigatório; o vendedor diz quando voltar a procurar o cliente. */
export function PerdidaSheet({ oport, etapaPerdidaId, onFechar, carga }: { oport: Oport | null; etapaPerdidaId?: string; onFechar: () => void; carga?: CargaEtapa }) {
  const toast = useToast();
  const qc = useQueryClient();
  const motivos = useMotivosPerda();
  const [motivo, setMotivo] = useState<string>("");
  const [obs, setObs] = useState("");
  const [retomar, setRetomar] = useState<"30" | "60" | "">("60");
  useReiniciarAoTrocar(oport?.id, () => { if (oport) { setMotivo(""); setObs(""); setRetomar("60"); } });
  const mover = useMutation({
    mutationFn: () => api.call(api.client.POST("/crm-campo/oportunidades/{id}/mover", { params: { path: { id: oport!.id } }, body: { etapa_id: etapaPerdidaId!, motivo_perda_id: motivo && motivo !== "outro" ? motivo : undefined, perda_obs: obs.trim() || undefined, retomar_em: retomar ? maisDias(Number(retomar)) : undefined, ...carga } })),
    onSuccess: () => { toast("Oportunidade marcada como perdida"); void qc.invalidateQueries({ queryKey: ["crm"] }); onFechar(); },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const pronto = !!etapaPerdidaId && ((!!motivo && motivo !== "outro") || obs.trim().length > 0) && !mover.isPending;
  if (!oport) return <Sheet open={false} onClose={onFechar} title="Marcar como perdida">{null}</Sheet>;
  return (
    <Sheet open onClose={onFechar} title="Marcar como perdida"
      footer={<><button type="button" className="btn" onClick={onFechar}>Cancelar</button><button type="button" className="btn danger" disabled={!pronto} onClick={() => mover.mutate()} data-testid="op-perdida-confirmar">Marcar como perdida</button></>}>
      <div className="op-form" data-testid="op-perdida">
        <ErroOpcoes q={motivos} oque="os motivos de perda" />
        <span className="crm-dica">{oport.titulo} · {oport.cliente}</span>
        <div className="cp-lab"><span>Motivo da perda</span><span className="crm-dica">obrigatório</span></div>
        <div className="op-chips" role="group" aria-label="Motivo da perda">
          {(motivos.data ?? []).map((m) => <button type="button" key={m.id} aria-pressed={motivo === m.id} onClick={() => setMotivo(m.id)}>{m.nome}</button>)}
          <button type="button" aria-pressed={motivo === "outro"} onClick={() => setMotivo("outro")} data-testid="op-motivo-outro">Outro</button>
        </div>
        <Field label="Observação" hint={motivo === "outro" ? "Informe o motivo: obrigatório em «Outro»." : undefined}><textarea className="in" rows={3} maxLength={500} value={obs} placeholder="Condição para nova oferta" onChange={(e) => setObs(e.target.value)} data-testid="op-perdida-obs" /></Field>
        <div className="cp-lab"><span>Retomar contato em</span></div>
        <div className="op-chips" role="group" aria-label="Retomar contato">
          {([["30", "30 dias"], ["60", "60 dias"], ["", "Não retomar"]] as const).map(([v, r]) => <button type="button" key={r} aria-pressed={retomar === v} onClick={() => setRetomar(v)}>{r}</button>)}
        </div>
      </div>
    </Sheet>
  );
}

/** Ao ganhar: «Gerar pedido» abre o orçamento de sempre já com o cliente (e liga o pedido salvo à oportunidade); «Agora não» só guarda. */
export function GanhaSheet({ oport, onFechar }: { oport: Oport | null; onFechar: () => void }) {
  const [ir, setIr] = useState(false);
  useReiniciarAoTrocar(oport?.id, () => setIr(false));
  if (!oport) return <Sheet open={false} onClose={onFechar} title="Oportunidade ganha">{null}</Sheet>;
  return (
    <Sheet open onClose={onFechar} title="Oportunidade ganha"
      footer={<><button type="button" className="btn" onClick={onFechar} data-testid="op-ganha-depois">Agora não</button>
        <Link to="/orcamentos/novo" search={{ cliente: oport.cliente_id, clienteNome: oport.cliente, oportunidade: oport.id } as never} className="btn primary" onClick={() => setIr(true)} aria-busy={ir} data-testid="op-gerar-pedido">Gerar pedido</Link></>}>
      <div className="op-form" data-testid="op-ganha">
        <p style={{ margin: 0 }}><b>{oport.titulo}</b> · {oport.cliente}</p>
        <p className="crm-vazio" style={{ margin: 0 }}>Oportunidade ganha. «Gerar pedido» abre o orçamento com o cliente já selecionado; ao salvar, ele fica vinculado a esta oportunidade. O pedido também pode ser gerado depois.</p>
      </div>
    </Sheet>
  );
}

/**
 * O fluxo de mudar de etapa, igual no celular e no computador: etapa aberta move direto; «perdida» pede o motivo; «ganha» move e oferece «Gerar pedido».
 * Devolve `mover(oportunidade, etapa)` e os nós das folhas para o chamador renderizar.
 */
export function useMoverOport(etapas: (Pick<EtapaOport, "id" | "tipo" | "nome"> & Partial<Pick<EtapaOport, "campos_exigidos" | "checklist">>)[]) {
  const toast = useToast();
  const qc = useQueryClient();
  const [perdida, setPerdida] = useState<Oport | null>(null);
  const [ganha, setGanha] = useState<Oport | null>(null);
  const [exigir, setExigir] = useState<{ o: Oport; e: EtapaOport } | null>(null);
  const [carga, setCarga] = useState<CargaEtapa | undefined>();
  const [errosEx, setErrosEx] = useState<Record<string, string>>({});
  const direto = useMutation({
    mutationFn: (v: { o: Oport; etapa: string; carga?: CargaEtapa }) => api.call(api.client.POST("/crm-campo/oportunidades/{id}/mover", { params: { path: { id: v.o.id } }, body: { etapa_id: v.etapa, ...v.carga } })),
    onSuccess: (r) => { void qc.invalidateQueries({ queryKey: ["crm"] }); setExigir(null); if (r.etapa_tipo === "ganha") setGanha(r); else toast(`Movida para ${r.etapa}`); },
    onError: (e) => { setErrosEx(e instanceof ApiError ? e.fields : {}); toast(msgErroSimples(e), "erro"); },
  });
  const mover = (o: Oport, etapaId: string) => {
    const e = etapas.find((x) => x.id === etapaId);
    if (!e || e.id === o.etapa_id) return;
    setErrosEx({});
    setCarga(undefined);
    if (exigente(e)) setExigir({ o, e: e as EtapaOport });
    else if (e.tipo === "perdida") setPerdida(o);
    else direto.mutate({ o, etapa: e.id });
  };
  const confirmarExigencias = (c: CargaEtapa) => {
    if (!exigir) return;
    if (exigir.e.tipo === "perdida") { setCarga(c); setPerdida(exigir.o); setExigir(null); }
    else direto.mutate({ o: exigir.o, etapa: exigir.e.id, carga: c });
  };
  const nodes = (
    <>
      <ExigenciasSheet oport={exigir?.o ?? null} etapa={exigir?.e ?? null} onFechar={() => setExigir(null)} onConfirmar={confirmarExigencias} ocupado={direto.isPending} erros={errosEx} />
      <PerdidaSheet oport={perdida} etapaPerdidaId={etapas.find((e) => e.tipo === "perdida")?.id} onFechar={() => setPerdida(null)} carga={carga} />
      <GanhaSheet oport={ganha} onFechar={() => setGanha(null)} />
    </>
  );
  return { mover, nodes, ocupado: direto.isPending };
}
