// ENT-02: «Montar cargas do dia». O servidor sugere uma carga por veículo, agrupando as vendas do dia por região; aqui o gestor ajusta
// arrastando as vendas entre as cargas (o mesmo arrastar do quadro, quadro-arrastar.ts; no teclado e no toque, «Mover para…») e cria todas de uma vez.
// Sem limite de capacidade e sem janela de horário (decisão do Rafael, 02/12/2026). O desenho reaproveita o quadro (quadro.css).
import type { Schemas } from "@nitrous/api-client";
import { ArrowsLeftRight, Check, MapPin, Truck } from "@phosphor-icons/react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { useRealce } from "../../lib/realce";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";
import { brl } from "../../lib/format";
import { ApiError } from "@nitrous/api-client";
import { api } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { AvisoWarn, Empty, Modal, Popover, Spinner, useToast } from "../../ui/ui";
import { radiosTeclado, useAbasTeclado } from "../../ui/useAbasTeclado";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { somaDias } from "./comum";
import { useArrastar } from "./quadro-arrastar";
import "./quadro.css";
import "./entregas.css";
import "./entregas-quadro.css";
import "./entregas-cargas-dia.css";
import { dataCurta, hojeISO } from "../../lib/datas";
import { ativosOuAtual, useFuncionarios } from "../../lib/listas-apoio";

type Sugerida = Schemas["CargaSugerida"];
type Parada = Schemas["ParadaSugerida"];
type Veiculo = Schemas["VeiculoEntrega"];

type Coluna = { veiculo_id: string; placa: string; descricao: string; entregador: string; regioes: string[]; paradas: Parada[] };
type Cartao = { p: Parada; col: string };
type Vista = "hoje" | "proximas" | "sem" | "todas";

function daSugestao(c: Sugerida, v: Veiculo | undefined): Coluna {
  return { veiculo_id: c.veiculo_id, placa: c.veiculo_placa, descricao: c.veiculo_descricao || v?.descricao || "", entregador: c.entregador_id ?? "", regioes: c.regioes, paradas: c.paradas };
}

function Conteudo({ p }: { p: Parada }) {
  return (
    <>
      <div className="l1">
        <b>venda nº {p.numero_venda}</b>
        <span>{p.prazo_entrega ? dataCurta(p.prazo_entrega) : "sem data"}{p.atrasada ? " · atrasada" : ""}</span>
      </div>
      <div className="cli">{p.cliente_nome || "Consumidor"}</div>
      <div className="end"><MapPin className="ic sm" aria-hidden /> {[p.bairro, p.cidade].filter(Boolean).join(" · ") || "Sem endereço"}</div>
      <div className="l3">
        <span className="vol num">{brl(p.total)}</span>
        <span className="vend">{p.itens} {p.itens === 1 ? "item" : "itens"}</span>
      </div>
    </>
  );
}

export default function MontarCargasDia({ onFechar, onCriadas }: { onFechar: () => void; onCriadas: (qtd: number) => void }) {
  const toast = useToast();
  const celular = useModoUI() === "celular";
  const [vista, setVista] = useState<Vista>("hoje");
  const [sel, setSel] = useState<Set<string> | null>(null); // null = todos os ativos
  const [cols, setCols] = useState<Coluna[]>([]);
  const [receber, setReceber] = useState<Record<string, boolean>>({});
  const [aba, setAba] = useState("");
  const abas = useAbasTeclado(cols.map((k) => k.veiculo_id), aba, true);
  const [mover, setMover] = useState<Cartao | null>(null);
  const [salvando, setSalvando] = useState(false);
  const enviar = useIntencao(); // ROB-48: o segundo toque em «Criar cargas do dia» reusa a chave e não cria as cargas de novo
  const [chegou, setChegou] = useRealce("", 480);
  const [falhas, setFalhas] = useState<{ col: string; msg: string }[]>([]);
  const dia = hojeISO();

  const veics = useQuery({ queryKey: ["/entregas/veiculos"], queryFn: () => api.call(api.client.GET("/entregas/veiculos")) });
  const ativos = (veics.data?.items ?? []).filter((v) => v.ativo);
  const escolhidos = sel ? ativos.filter((v) => sel.has(v.id)) : ativos;
  const funcs = useFuncionarios();
  const filtro = {
    hoje_atrasados: vista === "hoje" || undefined,
    prazo_de: vista === "proximas" ? somaDias(dia, 1) : undefined,
    sem_prazo: vista === "sem" || undefined,
    veiculo_ids: escolhidos.map((v) => v.id).join(",") || undefined,
  };
  const sug = useQuery({
    queryKey: ["/entregas/sugerir-cargas", filtro],
    enabled: escolhidos.length > 0,
    queryFn: () => api.call(api.client.GET("/entregas/sugerir-cargas", { params: { query: filtro } })),
    placeholderData: keepPreviousData,
    staleTime: 0,
  });
  // cada sugestão nova recomeça o quadro (o que foi arrastado antes é descartado)
  useEffect(() => {
    if (!sug.data || sug.isPlaceholderData) return;
    const cs = sug.data.cargas.map((c) => daSugestao(c, ativos.find((v) => v.id === c.veiculo_id)));
    setCols(cs);
    setReceber(Object.fromEntries(sug.data.cargas.flatMap((c) => c.paradas.map((p) => [p.pedido_id, p.receber]))));
    setAba((a) => (cs.some((c) => c.veiculo_id === a) ? a : cs[0]?.veiculo_id ?? ""));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- remonta só quando chega a sugestão; ativos muda a cada render
  }, [sug.data, sug.isPlaceholderData]);

  const cartoes: Cartao[] = useMemo(() => cols.flatMap((c) => c.paradas.map((p) => ({ p, col: c.veiculo_id }))), [cols]);
  const moverPara = (c: Cartao, para: string) => {
    if (para === c.col) return;
    setCols((cs) => cs.map((k) => (k.veiculo_id === c.col ? { ...k, paradas: k.paradas.filter((x) => x.pedido_id !== c.p.pedido_id) } : k.veiculo_id === para ? { ...k, paradas: [...k.paradas, c.p] } : k)));
    setChegou(c.p.pedido_id);
    const dest = cols.find((k) => k.veiculo_id === para);
    toast(`Venda nº ${c.p.numero_venda} movida para ${dest?.placa ?? "a carga"}`);
  };
  const { arr, alvo, voo, trilha, aoPressionar } = useArrastar<Cartao>({ travado: () => "", colunaDe: (c) => c.col, aoSoltar: (c, para) => moverPara(c, para) });

  const comVendas = cols.filter((c) => c.paradas.length > 0);
  const semEntregador = comVendas.filter((c) => !c.entregador);
  const total = comVendas.reduce((n, c) => n + c.paradas.length, 0);
  const criar = async () => {
    setSalvando(true);
    setFalhas([]);
    try {
      const body = { cargas: comVendas.map((c) => ({ veiculo_id: c.veiculo_id, entregador_id: c.entregador, paradas: c.paradas.map((p) => ({ pedido_id: p.pedido_id, receber: !!receber[p.pedido_id] && Number(p.a_receber_sugerido) > 0 })) })) };
      const r = await enviar(body, (chave) => api.call(api.client.POST("/entregas/cargas-do-dia", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      toast(r.cargas.length === 1 ? `Carga nº ${r.cargas[0]!.numero} montada` : `${r.cargas.length} cargas montadas`);
      onCriadas(r.cargas.length);
    } catch (e) {
      // o servidor aponta a carga que falhou: «cargas[n].paradas[i].pedido_id»
      const lista: { col: string; msg: string }[] = [];
      if (e instanceof ApiError) {
        for (const [campo, msg] of Object.entries(e.fields)) {
          const m = /^cargas\[(\d+)\]\.(.*)$/.exec(campo);
          const c = m ? comVendas[Number(m[1])] : undefined;
          const p = c && m && /^paradas\[(\d+)\]/.exec(m[2]!);
          const venda = c && p ? c.paradas[Number(p[1])] : undefined;
          if (c) lista.push({ col: c.veiculo_id, msg: `${c.placa}${venda ? `, venda nº ${venda.numero_venda}` : ""}: ${msg}` });
        }
      }
      setFalhas(lista);
      toast(lista.length ? "Nenhuma carga foi criada. Veja o que precisa de ajuste." : (e as Error).message || "Não foi possível montar as cargas.", "erro");
    } finally {
      setSalvando(false);
    }
  };

  const prazos = sug.data;
  const chips: [Vista, string][] = [["hoje", "Hoje e atrasadas"], ["proximas", "Próximos dias"], ["sem", "Sem data"], ["todas", "Todas"]];
  const alternarVeiculo = (id: string, on: boolean) => {
    const atual = new Set((sel ?? new Set(ativos.map((v) => v.id))));
    if (on) atual.add(id);
    else atual.delete(id);
    setSel(atual);
  };

  const seletorEntregador = (c: Coluna) => (
    <select
      className="ent-q-entregador"
      value={c.entregador}
      onChange={(e) => setCols((cs) => cs.map((k) => (k.veiculo_id === c.veiculo_id ? { ...k, entregador: e.target.value } : k)))}
      aria-label={`Entregador do veículo ${c.placa}`}
      data-testid="cargas-dia-entregador"
    >
      <option value="">Selecione o entregador…</option>
      {ativosOuAtual(funcs.data?.items, c.entregador).map((f) => <option key={f.id} value={f.id}>{f.nome}</option>)}
    </select>
  );

  const cartao = (c: Cartao, movel: boolean) => (
    <article
      key={c.p.pedido_id}
      className={`kc arrastavel ${arr?.item.p.pedido_id === c.p.pedido_id ? "fantasma" : ""} ${chegou === c.p.pedido_id ? "chegou" : ""}`}
      data-testid="cargas-dia-cartao"
      data-pedido={c.p.pedido_id}
      tabIndex={0}
      aria-roledescription="cartão arrastável"
      aria-label={`Venda nº ${c.p.numero_venda}, ${c.p.cliente_nome}, ${[c.p.bairro, c.p.cidade].filter(Boolean).join(", ")}`}
      onPointerDown={movel ? undefined : (e) => aoPressionar(e, c)}
      onContextMenu={(e) => e.preventDefault()}
    >
      <Conteudo p={c.p} />
      {Number(c.p.a_receber_sugerido) > 0 && (
        <label className="ent-q-receber"><input type="checkbox" checked={!!receber[c.p.pedido_id]} onChange={(e) => setReceber({ ...receber, [c.p.pedido_id]: e.target.checked })} /> Receber {brl(c.p.a_receber_sugerido)} na entrega</label>
      )}
      {movel ? (
        <button className="btn sm mover" onClick={() => setMover(c)} data-testid="cargas-dia-mover">
          <ArrowsLeftRight className="ic" />
          Mover para…
        </button>
      ) : (
        <Popover
          align="right"
          titulo="Mover para…"
          trigger={({ toggle, ref, open }) => (
            <button ref={ref} className="btn sm ghost mover-d" onClick={toggle} aria-expanded={open} aria-label={`Mover a venda nº ${c.p.numero_venda} para outra carga`} data-testid="cargas-dia-mover">
              <ArrowsLeftRight className="ic" />
              Mover
            </button>
          )}
        >
          {(close) => (
            <>
              {cols.map((k) => (
                <button key={k.veiculo_id} className="it" disabled={k.veiculo_id === c.col} onClick={() => (close(), moverPara(c, k.veiculo_id))} data-testid="cargas-dia-destino">
                  <Truck className="ic" />
                  {k.placa}{k.descricao ? ` · ${k.descricao}` : ""}
                  {k.veiculo_id === c.col && <Check className="ic" style={{ marginLeft: "auto" }} />}
                </button>
              ))}
            </>
          )}
        </Popover>
      )}
    </article>
  );

  const rotuloCol = (c: Coluna) => `${c.placa}${c.descricao ? ` · ${c.descricao}` : ""}`;
  const semVeiculo = !veics.isLoading && ativos.length === 0;
  const corpo = (
    <CorpoDaLista
      q={veics}
      oque="os veículos de entrega"
      vazio={semVeiculo ? <Empty icon={<Truck />} title="Nenhum veículo cadastrado" text="Cadastre os veículos em Vendas › Configurações de vendas › Veículos de entrega. Cada veículo ativo recebe uma carga sugerida." /> : null}
    >
      {() =>
        sug.isLoading ? (
          <Spinner />
        ) : sug.isError ? (
          <Empty title="Não foi possível sugerir as cargas" text="Tente novamente em instantes." />
        ) : cols.length === 0 ? (
          <Empty title={vista === "hoje" ? "Nenhuma venda com entrega para hoje" : "Nenhuma venda para entregar"} text="As vendas faturadas que ainda não estão em uma carga aparecem aqui, agrupadas por região." />
        ) : celular ? (
          <div id="cargas-dia-celular" data-testid="cargas-dia-quadro">
            <div className="sit-tabs" role="tablist" aria-label="Cargas sugeridas" {...abas.lista}>
              {cols.map((k) => (
                <button key={k.veiculo_id} role="tab" aria-selected={k.veiculo_id === aba} onClick={() => setAba(k.veiculo_id)} {...abas.aba(k.veiculo_id)}>
                  <Truck className="ic sm" />
                  {k.placa}
                  <span className="n num">{k.paradas.length}</span>
                </button>
              ))}
            </div>
            {cols.filter((k) => k.veiculo_id === aba).map((k) => (
              <div key={k.veiculo_id} {...abas.painel}>
                <p className="ent-q-regioes">{k.regioes.join(" · ") || "Sem vendas"}</p>
                {seletorEntregador(k)}
                <div className="lst-m">{k.paradas.length ? cartoes.filter((c) => c.col === k.veiculo_id).map((c) => cartao(c, true)) : <div className="kc-vazio">Nenhuma venda nesta carga.</div>}</div>
              </div>
            ))}
          </div>
        ) : (
          <div data-testid="cargas-dia-quadro">
            <div className="board" ref={trilha} id="quadro-trilha">
              {cols.map((k) => (
                <section key={k.veiculo_id} className={`col ${arr && alvo === k.veiculo_id && k.veiculo_id !== arr.item.col ? "alvo" : ""}`} data-col={k.veiculo_id} aria-label={`Carga ${rotuloCol(k)}`} data-testid="cargas-dia-coluna">
                  <header className="col-h">
                    <Truck className="ic" aria-hidden />
                    <h3>{rotuloCol(k)}</h3>
                    <span className="n num">{k.paradas.length}</span>
                    <span className="tot">{k.regioes.join(" · ") || "Sem vendas"}</span>
                  </header>
                  {seletorEntregador(k)}
                  <div className="cards">{k.paradas.length ? cartoes.filter((c) => c.col === k.veiculo_id).map((c) => cartao(c, false)) : <div className="kc-vazio">Solte vendas aqui.</div>}</div>
                </section>
              ))}
            </div>
            {arr && (
              <div ref={voo} className="kc voando" style={{ width: arr.w }} aria-hidden="true">
                <Conteudo p={arr.item.p} />
              </div>
            )}
          </div>
        )}
    </CorpoDaLista>
  );

  return (
    <Modal
      open
      onClose={onFechar}
      wide
      title="Montar cargas do dia"
      footer={
        <>
          <button className="btn" onClick={onFechar}>Cancelar</button>
          <button className="btn primary" disabled={!total || semEntregador.length > 0 || salvando} onClick={() => void criar()} data-testid="cargas-dia-criar">
            {comVendas.length > 1 ? `Criar ${comVendas.length} cargas` : "Criar a carga"}{total ? ` (${total} ${total === 1 ? "venda" : "vendas"})` : ""}
          </button>
        </>
      }
    >
      <div className="ent-nova ent-q-dia">
        <div className="ent-filtros">
          <div className="ent-chips" role="group" aria-label="Prazo de entrega">
            {chips.map(([k, l]) => (
              <button key={k} type="button" className="ent-chip" aria-pressed={vista === k} onClick={() => setVista(k)} data-testid={`cargas-dia-prazo-${k}`}>{l}</button>
            ))}
          </div>
        </div>
        {ativos.length > 1 && (
          <fieldset className="ent-q-veiculos" data-testid="cargas-dia-veiculos">
            <legend>Veículos nas entregas de hoje</legend>
            {ativos.map((v) => (
              <label key={v.id} className="ent-q-veiculo">
                <input type="checkbox" checked={sel ? sel.has(v.id) : true} onChange={(e) => alternarVeiculo(v.id, e.target.checked)} />
                {v.placa}{v.descricao ? ` · ${v.descricao}` : ""}
              </label>
            ))}
          </fieldset>
        )}
        {prazos?.truncado && (
          <AvisoWarn role="status" data-testid="cargas-dia-truncado">Apenas as primeiras {prazos.total_vendas} de {prazos.total_elegiveis} vendas foram incluídas na sugestão. Filtre por prazo para ver as demais.</AvisoWarn>
        )}
        {prazos && cols.length > 0 && (
          <p className="ent-sub" data-testid="cargas-dia-resumo">
            {prazos.total_vendas} {prazos.total_vendas === 1 ? "venda" : "vendas"} em {cols.length} {cols.length === 1 ? "carga" : "cargas"}, agrupadas por região
            {prazos.sem_ponto > 0 ? ` (${prazos.sem_ponto} apenas pelo bairro e cidade, sem o ponto do cliente no mapa)` : ""}. {celular ? "Use «Mover para…»" : "Arraste as vendas entre as cargas"} para ajustar; a alteração só é aplicada após a criação da carga.
          </p>
        )}
        {falhas.length > 0 && (
          <ul className="ent-q-falhas" role="alert" data-testid="cargas-dia-falhas">
            {falhas.map((f, i) => <li key={i}>{f.msg}</li>)}
          </ul>
        )}
        {cols.length > 0 && <ErroOpcoes q={funcs} oque="os entregadores" />}
        {corpo}
      </div>
      {mover && (
        <Modal open onClose={() => setMover(null)} title={`Mover venda nº ${mover.p.numero_venda} para…`}>
          <div className="opc" role="radiogroup" {...radiosTeclado(true)}>
            {cols.map((k) => {
              const atual = k.veiculo_id === mover.col;
              return (
                <button key={k.veiculo_id} role="radio" aria-checked={atual} className={atual ? "atual" : ""} onClick={() => { const c = mover; setMover(null); if (!atual) moverPara(c, k.veiculo_id); }}>
                  <Truck className="ic" />
                  <span>{rotuloCol(k)}</span>
                  {atual && <Check className="ic r" />}
                </button>
              );
            })}
          </div>
        </Modal>
      )}
    </Modal>
  );
}
