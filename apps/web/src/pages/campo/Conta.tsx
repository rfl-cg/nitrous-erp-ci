import { msgErro, msgErroSimples, msgErroLeitura } from "../../lib/erro";
import { acaoDoConflito } from "../../lib/versao-edicao";
import { type Schemas } from "@nitrous/api-client";
import { CaretRight, Percent, Plus, Tag, Trash, Warning, X } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { useDebouncedValor } from "../../lib/debounce";
import { brl } from "../../lib/format";
import { api } from "../../lib/session";
import { lojaDaTela } from "../../lib/loja-da-tela";
import { Input, Sheet, Spinner, useConfirm, useToast } from "../../ui/ui";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { Cheio, SeloPromo } from "./Promo";
import { OQUE } from "../../lib/nomes-apoio";
import { apiNum, n2, parseNum } from "../../lib/numeros";

// «Conta da venda» do campo (VC-03): a conta do LX-02 por item, antes de existir o pedido. Os números vêm todos do servidor
// (`POST /vendas/simulacao-item`); aqui não há conta nenhuma, só entrada e apresentação. Só para quem tem relatorios.custos.ver.

type Aliq = Schemas["AliquotaLoja"];
type Sim = Schemas["SimulacaoConta"];

/** O que vale para os percentuais: a loja (vazio), um perfil salvo ou uma lista só desta simulação. */
export type PerfilConta = { perfilId?: string; percentuais?: Aliq[] };

const pct = (v?: string) => (v ? `${n2(v)}%` : "—");
const nomes = (s: Sim) => s.percentuais.map((p) => p.nome).join(", ") || "nenhum percentual";

// TROCA-LOJA-63: a conta usa os percentuais e o custo da loja desta tela, não os da sessão que outra aba trocou
export const naLojaDaTela = (corpo: Schemas["SimulacaoEntrada"]): Schemas["SimulacaoEntrada"] => ({ loja_id: lojaDaTela()?.id, ...corpo });

export function useSimulacao(base: Schemas["SimulacaoEntrada"], habilitado = true) {
  const corpo = naLojaDaTela(base);
  return useQuery({
    queryKey: ["campo", "simulacao", corpo],
    enabled: habilitado,
    staleTime: 30_000,
    placeholderData: (anterior) => anterior,
    queryFn: () => api.call(api.client.POST("/vendas/simulacao-item", { body: corpo })),
  });
}

const corpoDe = (perfil: PerfilConta, base: Schemas["SimulacaoEntrada"]): Schemas["SimulacaoEntrada"] => ({
  ...base,
  ...(perfil.percentuais ? { percentuais: perfil.percentuais } : perfil.perfilId ? { perfil_id: perfil.perfilId } : {}),
});

/** Resultado em uma linha, para a folha do produto: «Prejuízo R$ 5,10» ou «Margem R$ 14,63 · 10%». */
export function ContaResumo({ itemId, preco, perfil, onAbrir }: { itemId: string; preco: string; perfil: PerfilConta; onAbrir: () => void }) {
  const p = useDebouncedValor(apiNum(preco), 300);
  const sim = useSimulacao(corpoDe(perfil, { item_id: itemId, preco: p }), !!p);
  const s = sim.data;
  return (
    <button type="button" className="cp-conta-lin" onClick={onAbrir} data-testid="campo-conta-abrir">
      <Percent className="ic" />
      <span className="cp-conta-t">Conta da venda</span>
      <span className="cp-conta-r">
        {!s ? (
          sim.isError ? <span className="status gry">Indisponível</span> : <Spinner />
        ) : s.selos.includes("sem_custo") ? (
          <span className="status wait">Sem custo</span>
        ) : s.prejuizo ? (
          <span className="status bad" data-testid="campo-conta-status">Prejuízo {brl(Math.abs(Number(s.sobra)))}</span>
        ) : (
          <span className="status ok" data-testid="campo-conta-status">Margem {brl(s.sobra)} · {pct(s.margem)}</span>
        )}
        <CaretRight className="ic" />
      </span>
    </button>
  );
}

/** Barra custo · sai do preço · sobra (ou o que falta). */
function Barra({ s }: { s: Sim }) {
  const custo = Number(s.custo) || 0;
  const sai = Number(s.sai) || 0;
  const sobra = Number(s.sobra) || 0;
  const total = Math.max(custo + sai + Math.max(sobra, 0) + Math.max(-sobra, 0), 0.01);
  return (
    <>
      <div className="cp-bar3" aria-hidden="true">
        <i style={{ flex: custo / total, background: "var(--text-3)", opacity: 0.6 }} />
        <i style={{ flex: sai / total, background: "var(--warning)" }} />
        {sobra >= 0 ? <i style={{ flex: sobra / total, background: "var(--success)" }} /> : <i style={{ flex: -sobra / total, background: "var(--danger)" }} />}
      </div>
      <div className="cp-leg"><span style={{ ["--c" as string]: "var(--text-3)" }}>custo</span><span style={{ ["--c" as string]: "var(--warning)" }}>descontado do preço</span><span style={{ ["--c" as string]: sobra >= 0 ? "var(--success)" : "var(--danger)" }}>{sobra >= 0 ? "margem" : "prejuízo"}</span></div>
    </>
  );
}

type ContaProps = {
  /** Sem item é a calculadora: o custo é digitado e não há «usar no pedido». */
  itemId?: string;
  nome: string;
  /** Preço de uma unidade (pt-BR), já com a promoção quando há; ponto de partida do «vender por». */
  preco?: string;
  /** campo-54: a promoção que o item recebe hoje (por unidade); vender acima dela avisa antes de usar. */
  promo?: { de: number; por: number; origem: string };
  perfil: PerfilConta;
  onPerfil: (p: PerfilConta) => void;
  onUsar?: (precoPtBr: string) => void;
  onClose: () => void;
};

export function ContaSheet({ itemId, nome, preco = "", promo, perfil, onPerfil, onUsar, onClose }: ContaProps) {
  const calculadora = !itemId;
  const [margem, setMargem] = useState("10");
  const [vender, setVender] = useState(preco);
  const [custo, setCusto] = useState("");
  const [perc, setPerc] = useState(false);
  const m = useDebouncedValor(apiNum(margem), 300);
  const v = useDebouncedValor(apiNum(vender), 300);
  const c = useDebouncedValor(apiNum(custo), 300);

  const base: Schemas["SimulacaoEntrada"] = calculadora ? { custo: c || "0", margem_desejada: m || undefined } : { item_id: itemId, preco: v || undefined, margem_desejada: m || undefined };
  const sim = useSimulacao(corpoDe(perfil, base), calculadora ? !!c : true);
  // calculadora: a venda é testada no preço que entrega a margem desejada (segunda conta, mesmo endpoint)
  const precoCalc = calculadora ? sim.data?.preco_com_margem : undefined;
  const sim2 = useSimulacao(corpoDe(perfil, { custo: c || "0", preco: precoCalc, margem_desejada: m || undefined }), calculadora && !!precoCalc);
  const s = calculadora ? sim2.data : sim.data;
  const usar = (valor?: string) => valor && setVender(n2(valor));
  const acimaDaPromo = !!promo && (parseNum(vender) || 0) > promo.por + 0.004;

  const corpo = (
    <div className="cp-conta" data-testid="campo-conta">
      {promo && (
        <p className="cp-promo" data-testid="campo-conta-promo">
          <SeloPromo origem={promo.origem} />
          <span><Cheio de={promo.de} /><b className="num">{brl(promo.por)}</b> por unidade</span>
        </p>
      )}
      {calculadora && (
        <label className="cp-fld">
          Custo
          <span className="cp-inp"><span className="u">R$</span><Input kind="moeda" value={custo} onChange={(e) => setCusto(e.target.value)} aria-label="Custo" data-testid="campo-conta-custo" placeholder="0,00" autoFocus /></span>
        </label>
      )}
      {!calculadora && s && !s.selos.includes("sem_custo") && (
        <div className={`cp-alerta ${s.prejuizo ? "bad" : "ok"}`} role="status" data-testid="campo-conta-aviso">
          {s.prejuizo ? (
            <>No preço de {brl(s.preco)} esta venda resulta em <b>prejuízo de {brl(Math.abs(Number(s.sobra)))}</b>.{s.minimo_sem_prejuizo && <> Sem prejuízo apenas a partir de <b>{brl(s.minimo_sem_prejuizo)}</b>.</>}</>
          ) : (
            <>No preço de {brl(s.preco)} a margem desta venda é de <b>{brl(s.sobra)}</b> ({pct(s.margem)} do preço).</>
          )}
        </div>
      )}
      {s?.selos.includes("sem_custo") && <div className="cp-alerta wait" role="status">Este item está sem custo cadastrado: a conta não é confiável.</div>}
      <div className="cp-kv2">
        <div><small>Custo no ERP</small><b className="num" data-testid="campo-conta-custo-valor">{sim.data ? brl(sim.data.custo) : "—"}</b></div>
        <div>
          <small>Mínimo sem prejuízo</small>
          <b className="num" data-testid="campo-conta-minimo">{sim.data?.minimo_sem_prejuizo ? brl(sim.data.minimo_sem_prejuizo) : "—"}</b>
          {!calculadora && sim.data?.minimo_sem_prejuizo && <button type="button" className="cp-usa" onClick={() => usar(sim.data?.minimo_sem_prejuizo)} data-testid="campo-conta-usar-minimo">Toque para usar</button>}
        </div>
      </div>
      <div className="cp-par">
        <label className="cp-fld">
          Margem desejada
          <span className="cp-inp"><Input kind="moeda" value={margem} onChange={(e) => setMargem(e.target.value)} aria-label="Margem desejada" data-testid="campo-conta-margem" /><span className="u">%</span></span>
        </label>
        {!calculadora && (
          <label className="cp-fld">
            Vender por
            <span className="cp-inp"><span className="u">R$</span><Input kind="moeda" value={vender} onChange={(e) => setVender(e.target.value)} aria-label="Vender por" data-testid="campo-conta-vender" /></span>
          </label>
        )}
      </div>
      <div className="cp-box">
        <div className="cp-box-l">
          Com a margem de {pct(sim.data?.margem_desejada)}:{" "}
          <b className="num" data-testid="campo-conta-com-margem">{sim.data?.preco_com_margem ? brl(sim.data.preco_com_margem) : "—"}</b>
          {!calculadora && sim.data?.preco_com_margem && <button type="button" className="cp-usa" onClick={() => usar(sim.data?.preco_com_margem)} data-testid="campo-conta-usar-margem">Toque para usar</button>}
        </div>
        {s && <Barra s={s} />}
      </div>
      {s && (
        <div className="cp-res" data-testid="campo-conta-resultado">
          <div><span>Descontado do preço ({pct(s.sai_pct)})</span><b className="num">{brl(s.sai)}</b></div>
          <div className={s.prejuizo ? "bad" : "ok"}><span>{s.prejuizo ? "Prejuízo nesta venda" : "Margem"}<small>{pct(s.margem)} do preço</small></span><b className="num" data-testid="campo-conta-sobra">{brl(s.sobra)}</b></div>
        </div>
      )}
      <button type="button" className="cp-linha-btn" onClick={() => setPerc(true)} data-testid="campo-conta-percentuais">
        <span className="ico"><Percent className="ic" /></span>
        <span className="tx"><b>Descontado do preço · {pct(sim.data?.total_pct)}</b><small>{sim.data ? `${nomes(sim.data)} · perfil “${sim.data.origem === "perfil" ? sim.data.perfil_nome : sim.data.origem === "manual" ? "ajustado" : "Da loja"}”` : "…"}</small></span>
        <CaretRight className="ic" />
      </button>
      {sim.isError && <p className="cp-erro" role="alert">{msgErroLeitura(sim.error, "Não foi possível calcular.")}</p>}
      {calculadora && <ErroOpcoes q={sim2} oque={OQUE.contaVenda} />}
      {perc && (
        <PercentuaisSheet
          atual={sim.data?.percentuais ?? []}
          itemId={itemId}
          perfil={perfil}
          onAplicar={(p) => (onPerfil(p), setPerc(false))}
          onClose={() => setPerc(false)}
        />
      )}
    </div>
  );

  return (
    <Sheet
      open
      onClose={onClose}
      title={calculadora ? "Calculadora da venda" : "Conta da venda"}
      footer={
        !calculadora && onUsar ? (
          <div className="cp-ft">
            {acimaDaPromo && (
              <div className="cp-alerta wait" role="alert" data-testid="campo-conta-acima-promo">
                <Warning className="ic" />
                <span>Acima do preço da promoção ({brl(promo.por)}). Usando {brl(parseNum(vender))}, este item é vendido sem a promoção.</span>
              </div>
            )}
            <button type="button" className="btn primary cp-cta" disabled={!v} onClick={() => (onUsar(vender), onClose())} data-testid="campo-conta-usar-preco">Usar {brl(parseNum(vender))} no pedido</button>
          </div>
        ) : undefined
      }
    >
      <p className="cp-sub">{calculadora ? "Sem produto · custo digitado" : nome}<span className="status gry cp-so">Apenas com permissão</span></p>
      {corpo}
    </Sheet>
  );
}

type LinhaPerc = { nome: string; percentual: string; base: "preco" | "agregado" };

/** Percentuais que saem do preço: perfis salvos da pessoa, edição só desta simulação, «Salvar como perfil…». */
function PercentuaisSheet({ atual, itemId, perfil, onAplicar, onClose }: { atual: Aliq[]; itemId?: string; perfil: PerfilConta; onAplicar: (p: PerfilConta) => void; onClose: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const perfis = useQuery({ queryKey: ["campo", "perfis"], queryFn: () => api.call(api.client.GET("/campo/perfis-percentuais")) });
  const loja = useSimulacao(itemId ? { item_id: itemId } : { custo: "1" });
  const emLinhas = (xs: Aliq[]): LinhaPerc[] => xs.map((a) => ({ nome: a.nome, percentual: n2(a.percentual), base: (a.base ?? "preco") as LinhaPerc["base"] }));
  const [sel, setSel] = useState<string>(perfil.perfilId ?? (perfil.percentuais ? "novo" : "loja"));
  const [lista, setLista] = useState<LinhaPerc[]>(() => emLinhas(atual));
  const [editado, setEditado] = useState(false);
  const [nomeNovo, setNomeNovo] = useState<string | null>(null);
  const [perfisCarregados, setPerfisCarregados] = useState(perfis.data);
  useEffect(() => {
    if (!perfisCarregados && perfis.data) setPerfisCarregados(perfis.data);
  }, [perfis.data, perfisCarregados]);
  const selecionado = perfis.data?.find((p) => p.id === sel);
  const total = lista.reduce((t, l) => t + (parseNum(l.percentual) || 0), 0);
  const aliqs = (): Aliq[] => lista.filter((l) => l.nome.trim()).map((l) => ({ nome: l.nome.trim(), percentual: apiNum(l.percentual) || "0", base: l.base }));

  const escolher = (id: string) => {
    setPerfisCarregados(perfis.data);
    setSel(id);
    setEditado(id === "novo");
    setNomeNovo(null);
    if (id === "loja") setLista(emLinhas(loja.data?.percentuais ?? []));
    else if (id === "novo") setLista([]);
    else setLista(emLinhas(perfis.data?.find((p) => p.id === id)?.itens ?? []));
  };
  const muda = (i: number, mod: Partial<LinhaPerc>) => (setEditado(true), setLista((l) => l.map((x, j) => (j === i ? { ...x, ...mod } : x))));

  const salvar = async () => {
    const nome = (nomeNovo ?? "").trim();
    if (!nome || !perfisCarregados) return;
    const existente = perfisCarregados.find((p) => p.nome.toLowerCase() === nome.toLowerCase());
    const versao = existente?.atualizado_em ?? "1970-01-01T00:00:00Z";
    try {
      const p = await api.call(api.client.POST("/campo/perfis-percentuais", { body: { nome, itens: aliqs(), versao } }));
      await qc.invalidateQueries({ queryKey: ["campo", "perfis"] });
      setPerfisCarregados((lista) => [...(lista ?? []).filter((x) => x.id !== p.id), p]);
      setSel(p.id);
      setEditado(false);
      setNomeNovo(null);
      toast(`Perfil “${p.nome}” salvo.`);
    } catch (e) {
      toast(msgErro(e, "Não foi possível salvar o perfil."), "erro", acaoDoConflito(e));
    }
  };
  const apagar = async () => {
    if (!selecionado || !(await confirm(`Excluir o perfil “${selecionado.nome}”?`, "Ele é removido da sua conta, em todos os aparelhos.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/campo/perfis-percentuais/{id}", { params: { path: { id: selecionado.id } } }));
      await qc.invalidateQueries({ queryKey: ["campo", "perfis"] });
      if (perfil.perfilId === selecionado.id) onAplicar({});
      escolher("loja");
      setPerfisCarregados((lista) => lista?.filter((x) => x.id !== selecionado.id));
      toast("Perfil excluído.");
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  const aplicar = () => {
    if (!editado && sel === "loja") return onAplicar({});
    if (!editado && selecionado) return onAplicar({ perfilId: selecionado.id });
    onAplicar({ percentuais: aliqs() });
  };

  return (
    <Sheet open onClose={onClose} title="Valores descontados do preço" footer={<button type="button" className="btn primary cp-cta" onClick={aplicar} data-testid="campo-perc-aplicar">Aplicar à conta</button>}>
      <p className="cp-sub">Apenas para esta simulação · não altera a loja</p>
      <ErroOpcoes q={loja} oque={OQUE.percentuaisLoja} />
      <div className="cp-lab">Perfil</div>
      {/* sem os perfis salvos só sobram «Da loja» e «Novo», e «Salvar» fica desligado sem dizer por quê */}
      <ErroOpcoes q={perfis} oque="os perfis salvos" />
      <div className="cp-chips" role="group" aria-label="Perfil de percentuais">
        <button type="button" className={`cp-chip ${sel === "loja" ? "on" : ""}`} aria-pressed={sel === "loja"} onClick={() => escolher("loja")}>Da loja</button>
        {(perfis.data ?? []).map((p) => (
          <button key={p.id} type="button" className={`cp-chip ${sel === p.id ? "on" : ""}`} aria-pressed={sel === p.id} onClick={() => escolher(p.id)} data-testid="campo-perfil">{p.nome}</button>
        ))}
        <button type="button" className={`cp-chip dash ${sel === "novo" ? "on" : ""}`} onClick={() => escolher("novo")} data-testid="campo-perfil-novo"><Plus className="ic" />Novo</button>
      </div>
      <ul className="cp-perc" aria-label="Percentuais">
        {lista.map((l, i) => (
          <li key={i} data-testid="campo-perc-linha">
            <Input value={l.nome} maxLength={40} placeholder="Nome (ICMS, comissão…)" aria-label="Nome do percentual" onChange={(e) => muda(i, { nome: e.target.value })} />
            <span className="cp-inp"><Input kind="moeda" value={l.percentual} aria-label="Percentual" onChange={(e) => muda(i, { percentual: e.target.value })} /><span className="u">%</span></span>
            <button type="button" className="cp-x" aria-label={`Remover ${l.nome || "percentual"}`} onClick={() => (setEditado(true), setLista((x) => x.filter((_, j) => j !== i)))}><X className="ic" /></button>
          </li>
        ))}
        <li className="cp-perc-tot"><span>Total descontado do preço</span><b className="num" data-testid="campo-perc-total">{n2(total)}%</b></li>
      </ul>
      {lista.length < 6 && (
        <button type="button" className="cp-linha-acao" onClick={() => (setEditado(true), setLista((l) => [...l, { nome: "", percentual: "", base: "preco" }]))} data-testid="campo-perc-adicionar"><Plus className="ic" />Adicionar percentual</button>
      )}
      {nomeNovo === null ? (
        <button type="button" className="cp-linha-acao" onClick={() => setNomeNovo(selecionado?.nome ?? "")} disabled={!lista.length} data-testid="campo-perfil-salvar"><Tag className="ic" />Salvar como perfil…</button>
      ) : (
        <div className="cp-salvar">
          <Input value={nomeNovo} maxLength={40} placeholder="Nome do perfil" aria-label="Nome do perfil" onChange={(e) => setNomeNovo(e.target.value)} data-testid="campo-perfil-nome" autoFocus />
          <button type="button" className="btn primary" onClick={() => void salvar()} disabled={!nomeNovo.trim() || !perfisCarregados} data-testid="campo-perfil-confirmar">Salvar</button>
        </div>
      )}
      {selecionado && (
        <button type="button" className="cp-linha-acao perigo" onClick={() => void apagar()} data-testid="campo-perfil-apagar"><Trash className="ic" />Excluir o perfil “{selecionado.nome}”</button>
      )}
      <p className="cp-dica">Perfis ficam na sua conta e são válidos em todos os aparelhos. Visível apenas a quem tem permissão de custo.</p>
      {node}
    </Sheet>
  );
}

/** Calculadora avulsa do topo do catálogo: a mesma Conta, sem produto. */
export function Calculadora({ onClose }: { onClose: () => void }) {
  const [perfil, setPerfil] = useState<PerfilConta>({});
  const stable = useMemo(() => perfil, [perfil]);
  return <ContaSheet nome="" perfil={stable} onPerfil={setPerfil} onClose={onClose} />;
}
