// LX-07b: quadro (kanban) das Entregas, segunda visão da tela Vendas › Entregas. Reaproveita o desenho aprovado do quadro de pedidos
// (YT-06, design/quadro-pedidos-preview.html): o mesmo arrastar (quadro-arrastar.ts), as mesmas colunas, abas e «Mover para…» no celular.
// Cada cartão é uma parada (uma venda numa carga). Mover o cartão faz o mesmo que as ações da carga, com as mesmas validações:
//   A separar → Na carga (separação completa) → Em rota (a carga sai) → Entregue (prova obrigatória) ou Não entregue (motivo);
//   Entregue/Não entregue → Em rota desfaz a entrega. Qualquer outro movimento é recusado com o motivo.
import type { Schemas } from "@nitrous/api-client";
import { ArrowsLeftRight, Check, DotsThreeVertical, Eye, Lock, Warning } from "@phosphor-icons/react";
import { useQueries, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";
import { useRealce } from "../../lib/realce";
import { brl } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { CamposProva, ConfirmarProva, useProvaEntrega } from "../../ui/ProvaEntrega";
import { Modal, Popover, useToast } from "../../ui/ui";
import { radiosTeclado, useAbasTeclado } from "../../ui/useAbasTeclado";
import { useArrastar } from "./quadro-arrastar";
import "./quadro.css";
import "./entregas-quadro.css";
import { FUSO_BRASILIA, fmtDiaMes } from "../../lib/datas";
import { numeroPlano } from "../../lib/numeros";
import { MOTIVOS_NAO_ENTREGUE } from "../../lib/offline/entregas-regras";

type Resumo = Schemas["CargaResumo"];
type Carga = Schemas["CargaEntrega"];
type Parada = Schemas["ParadaEntrega"];

type ColId = "separar" | "pronta" | "rota" | "entregue" | "voltou";
const COLUNAS: { id: ColId; nome: string; cor: string; vazio: string }[] = [
  { id: "separar", nome: "A separar", cor: "cinza", vazio: "Nenhuma parada em separação." },
  { id: "pronta", nome: "Na carga", cor: "azul", vazio: "Nenhuma carga pronta para sair." },
  { id: "rota", nome: "Em rota", cor: "laranja", vazio: "Nenhuma carga em rota agora." },
  { id: "entregue", nome: "Entregue", cor: "verde", vazio: "Nenhuma entrega feita ainda." },
  { id: "voltou", nome: "Não entregue", cor: "vermelho", vazio: "Nenhum retorno." },
];
const NOME: Record<ColId, string> = { separar: "A separar", pronta: "Na carga", rota: "Em rota", entregue: "Entregue", voltou: "Não entregue" };
const PARADA_ROTULO: Record<string, string> = { chegou: "No local", adiada: "Adiada" };

export type CartaoEntrega = { carga: Carga; parada: Parada; col: ColId };

/** Em que coluna a parada está: a parada encerrada manda; senão vale a situação da carga. */
function colunaDe(c: Carga, p: Parada): ColId | null {
  if (p.status === "entregue") return "entregue";
  if (p.status === "nao_entregue") return "voltou";
  if (c.status === "separando") return "separar";
  if (c.status === "pronta") return "pronta";
  if (c.status === "em_rota") return "rota";
  return null; // carga cancelada (ou concluída sem parada aberta)
}

/** O que cada coluna de destino exige de permissão (a mesma das ações da carga). */
const PERM_DESTINO: Record<ColId, string> = { separar: "vendas.entregas.criar|vendas.entregas.editar", pronta: "vendas.entregas.criar|vendas.entregas.editar", rota: "vendas.entregas.editar", entregue: "vendas.entregas.editar", voltou: "vendas.entregas.editar" };

type Decisao = { erro: string } | { tipo: "separar" | "sair" | "entregar" | "falhar" | "desfazer" };

/** A regra do movimento (origem → destino), sem permissão: ela é conferida à parte. */
function decidir(de: ColId, para: ColId): Decisao {
  if (de === "separar" && para === "pronta") return { tipo: "separar" };
  if (de === "pronta" && para === "rota") return { tipo: "sair" };
  if (de === "rota" && para === "entregue") return { tipo: "entregar" };
  if (de === "rota" && para === "voltou") return { tipo: "falhar" };
  if ((de === "entregue" || de === "voltou") && para === "rota") return { tipo: "desfazer" };
  if (de === "separar" && para === "rota") return { erro: "Conclua a separação antes de a carga sair para a rota." };
  if ((de === "separar" || de === "pronta") && (para === "entregue" || para === "voltou")) return { erro: "A carga ainda não está em rota. Envie a carga para a rota antes de registrar a entrega." };
  if ((para === "separar" || para === "pronta") && de !== "separar") return { erro: de === "pronta" || de === "rota" ? "A carga já está montada: a separação não pode ser desfeita nesta tela." : "Para refazer, mova o cartão para Em rota (isso desfaz a entrega)." };
  if (de === "pronta" && para === "separar") return { erro: "A separação é ajustada na própria carga." };
  if (de === "entregue" && para === "voltou") return { erro: "Para marcar como não entregue, desfaça a entrega antes (mova o cartão para Em rota)." };
  if (de === "voltou" && para === "entregue") return { erro: "Para entregar, desfaça a falha antes (mova o cartão para Em rota)." };
  return { erro: "Esse movimento não é permitido." };
}

const diaBR = (iso: string) => fmtDiaMes(iso, FUSO_BRASILIA);
const volumes = (p: Parada) => {
  const n = p.itens.reduce((a, i) => a + Number(i.quantidade), 0);
  const t = Number.isInteger(n) ? String(n) : numeroPlano(n, 3).replace(/0+$/, "");
  return `${t} ${n === 1 ? "volume" : "volumes"}`;
};

function Conteudo({ c }: { c: CartaoEntrega }) {
  const { carga, parada } = c;
  return (
    <>
      <div className="l1">
        <b>venda nº {parada.numero_venda}</b>
        <span>{diaBR(carga.criada_em)}</span>
      </div>
      <div className="cli">{parada.cliente_nome || "Consumidor"}</div>
      <div className="end">{parada.endereco || "Sem endereço"}</div>
      <div className="l3">
        <span className="vol">{volumes(parada)}</span>
        <span className="vend">Carga nº {carga.numero} · {carga.entregador_nome}</span>
      </div>
      {(PARADA_ROTULO[parada.status] || parada.pendencia) && (
        <div className="pend">
          {PARADA_ROTULO[parada.status] && c.col === "rota" && <span className="status s-info">{PARADA_ROTULO[parada.status]}</span>}
          {parada.pendencia && <span className="status s-wait"><Warning className="ic sm" weight="fill" />Pendência</span>}
        </div>
      )}
    </>
  );
}

/** O «Carregando…» à vista nas colunas vazias; quem anuncia é o aviso único do alto do quadro (`avisoCarregando`). */
function TextoCarregando() {
  return <span aria-hidden="true">Carregando…</span>;
}

type Props = { cargas: Resumo[]; aoAbrirCarga: (id: string) => void };

function EntregasQuadro({ cargas, aoAbrirCarga }: Props) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const celular = useModoUI() === "celular";
  const [aba, setAba] = useState<ColId>("separar");
  const [mover, setMover] = useState<CartaoEntrega | null>(null);
  const [conf, setConf] = useState<{ c: CartaoEntrega; tipo: "separar" | "sair" | "desfazer" } | null>(null);
  const [prova, setProva] = useState<CartaoEntrega | null>(null);
  const [falha, setFalha] = useState<CartaoEntrega | null>(null);
  const [ocupado, setOcupado] = useState<Set<string>>(new Set());
  const [chegou, setChegou] = useRealce<Set<string>>(new Set(), 480);

  const abertas = useMemo(() => cargas.filter((c) => c.status !== "cancelada"), [cargas]);
  const detalhes = useQueries({
    queries: abertas.map((c) => ({
      queryKey: ["/entregas", c.id],
      queryFn: () => api.call(api.client.GET("/entregas/{id}", { params: { path: { id: c.id } } })),
      refetchInterval: 20_000,
      staleTime: 5_000,
    })),
  });
  const carregando = detalhes.some((d) => d.isLoading);
  // A11Y-26: a região viva nasce vazia e só ganha o texto depois de montada; texto presente já na montagem muitos leitores de tela não anunciam.
  const [anuncio, setAnuncio] = useState("");
  useEffect(() => setAnuncio(carregando ? "Carregando as entregas…" : ""), [carregando]);
  const cartoes = useMemo(() => {
    const out: CartaoEntrega[] = [];
    for (const d of detalhes) {
      const c = d.data;
      if (!c) continue;
      for (const p of c.paradas) {
        const col = colunaDe(c, p);
        if (col) out.push({ carga: c, parada: p, col });
      }
    }
    return out;
    // eslint-disable-next-line react-hooks/exhaustive-deps -- compara as consultas pela data de atualização (o vetor vem novo a cada render)
  }, [detalhes.map((d) => d.dataUpdatedAt).join("|"), abertas.map((c) => c.id).join("|")]);

  const podeMexer = can("vendas.entregas.criar|vendas.entregas.editar");
  const travadaCol = (col: ColId) => !can(PERM_DESTINO[col]);
  const fixo = (c: CartaoEntrega) => (!podeMexer ? "Você não tem permissão para mover entregas." : ocupado.has(c.carga.id) ? "Aguarde: esta carga está sendo atualizada." : "");

  const marcar = (ids: string[]) => {
    setChegou(new Set(ids));
  };
  const rodar = async (c: CartaoEntrega, f: () => Promise<Carga>, msg: string) => {
    const id = c.carga.id;
    setOcupado((s) => new Set(s).add(id));
    try {
      const nova = await f();
      qc.setQueryData(["/entregas", id], nova);
      marcar(nova.paradas.map((p) => p.id));
      void qc.invalidateQueries({ queryKey: ["/entregas"] });
      toast(msg);
      return true;
    } catch (e) {
      toast((e as Error).message || "Não foi possível mover.", "erro");
      return false;
    } finally {
      setOcupado((s) => {
        const n = new Set(s);
        n.delete(id);
        return n;
      });
    }
  };
  const path = (c: CartaoEntrega) => ({ params: { path: { id: c.carga.id, parada_id: c.parada.id } } });

  const pedir = (c: CartaoEntrega, para: ColId) => {
    if (para === c.col) return;
    const d = decidir(c.col, para);
    if ("erro" in d) return void toast(d.erro, "erro");
    if (travadaCol(para) && !(d.tipo === "desfazer" && can("vendas.entregas.excluir"))) return void toast("Seu perfil não pode mover cartões para esta coluna.", "erro");
    if (d.tipo === "desfazer") {
      if (!can("vendas.entregas.excluir")) return void toast("Apenas quem pode cancelar entregas desfaz uma entrega.", "erro");
      return setConf({ c, tipo: "desfazer" });
    }
    if (d.tipo === "entregar") return setProva(c);
    if (d.tipo === "falhar") return setFalha(c);
    setConf({ c, tipo: d.tipo });
  };

  const executarConf = async () => {
    if (!conf) return;
    const { c, tipo } = conf;
    setConf(null);
    if (tipo === "separar") await rodar(c, () => api.call(api.client.PUT("/entregas/{id}/separacao", { params: { path: { id: c.carga.id } }, body: { conferida_papel: true } })), `Carga nº ${c.carga.numero} separada`);
    else if (tipo === "sair") await rodar(c, () => api.call(api.client.POST("/entregas/{id}/sair", { params: { path: { id: c.carga.id } } })), `Carga nº ${c.carga.numero} em rota de entrega`);
    else await rodar(c, () => api.call(api.client.POST("/entregas/{id}/paradas/{parada_id}/desfazer", path(c))), "Entrega desfeita: a parada voltou para a rota");
  };

  // ---------- arrastar ----------
  const { arr, alvo, voo, trilha, soltou, aoPressionar } = useArrastar<CartaoEntrega>({ travado: fixo, colunaDe: (c) => c.col, aoSoltar: (c, para) => pedir(c, para as ColId) });
  const abrir = (c: CartaoEntrega) => aoAbrirCarga(c.carga.id);
  const porColuna = (id: ColId) => cartoes.filter((c) => c.col === id);
  const abaAtual = aba;
  const abas = useAbasTeclado(COLUNAS.map((k) => k.id), abaAtual, true);

  const cartao = (c: CartaoEntrega, movel: boolean) => {
    const bloqueio = fixo(c);
    const id = c.parada.id;
    return (
      <article
        key={id}
        className={`kc ${bloqueio ? "" : "arrastavel"} ${ocupado.has(c.carga.id) ? "ocupado" : ""} ${arr?.item.parada.id === id ? "fantasma" : ""} ${chegou.has(id) ? "chegou" : ""}`}
        data-id={id}
        data-testid="cartao-entrega"
        tabIndex={0}
        aria-roledescription={bloqueio ? undefined : "cartão arrastável"}
        aria-label={`Venda nº ${c.parada.numero_venda}, ${c.parada.cliente_nome}, carga nº ${c.carga.numero}, ${NOME[c.col]}`}
        title={bloqueio || undefined}
        onPointerDown={movel ? undefined : (e) => aoPressionar(e, c)}
        onContextMenu={(e) => e.preventDefault()}
        onClick={(e) => !(e.target as HTMLElement).closest("button,a,.pop") && !soltou.current && abrir(c)}
        onKeyDown={(e) => e.key === "Enter" && e.target === e.currentTarget && abrir(c)}
      >
        <Conteudo c={c} />
        {movel ? (
          !bloqueio && (
            <button className="btn sm mover" onClick={() => setMover(c)} data-testid="mover-para">
              <ArrowsLeftRight className="ic" />
              Mover para…
            </button>
          )
        ) : (
          <Popover
            align="right"
            trigger={({ toggle, ref, open }) => (
              <button ref={ref} className="icon-btn mn" onClick={toggle} aria-expanded={open} aria-label={`Ações da venda nº ${c.parada.numero_venda}`}>
                <DotsThreeVertical className="ic" />
              </button>
            )}
          >
            {(close) => (
              <>
                <button className="it" onClick={() => (close(), abrir(c))}>
                  <Eye className="ic" />
                  Ver a carga
                </button>
                {!bloqueio && (
                  <>
                    <div className="sep" />
                    <div className="it muted" style={{ cursor: "default" }}>Mover para…</div>
                    {COLUNAS.map((k) => (
                      <button key={k.id} className="it" disabled={k.id === c.col} onClick={() => (close(), pedir(c, k.id))} data-testid={`mover-${k.nome}`}>
                        <span className={`sit-${k.cor}`} style={{ background: "none" }}><i className="sit-dot" /></span>
                        {k.nome}
                        {k.id === c.col && <Check className="ic" style={{ marginLeft: "auto" }} />}
                      </button>
                    ))}
                  </>
                )}
              </>
            )}
          </Popover>
        )}
      </article>
    );
  };

  const avisoCarregando = <span className="sr-only" role="status">{anuncio}</span>; // um aviso só para o leitor de tela; o texto das colunas é só visual
  const aviso = <p className="quadro-nota">Exibe as cargas do dia selecionado. Arrastar um cartão tem o mesmo efeito das ações da carga.</p>;
  const msgTravada = (
    <p className="col-msg">
      <Lock className="ic sm" />
      <span>Seu perfil não pode mover cartões para esta coluna.</span>
    </p>
  );

  const sheetMover = mover && (
    <Modal open onClose={() => setMover(null)} title={`Mover venda nº ${mover.parada.numero_venda} para…`}>
      <div className="opc" role="radiogroup" {...radiosTeclado(true)}>
        {COLUNAS.map((k) => {
          const atual = k.id === mover.col;
          return (
            <button key={k.id} role="radio" aria-checked={atual} className={atual ? "atual" : ""} onClick={() => { const c = mover; setMover(null); if (!atual) pedir(c, k.id); }}>
              <span className={`sit-${k.cor}`} style={{ background: "none" }}><i className="sit-dot" /></span>
              <span>{k.nome}</span>
              {atual && <Check className="ic r" />}
            </button>
          );
        })}
      </div>
    </Modal>
  );

  const textosConf = conf && (() => {
    const n = conf.c.carga.paradas.length;
    if (conf.tipo === "separar") return { titulo: `Marcar a carga nº ${conf.c.carga.numero} como separada?`, corpo: `Todos os itens das ${n} ${n === 1 ? "parada" : "paradas"} da carga são considerados separados (como «Conferido no papel»). A venda não é alterada.`, rotulo: "Marcar como separada", perigo: false };
    if (conf.tipo === "sair") return { titulo: `A carga nº ${conf.c.carga.numero} sai para a entrega?`, corpo: `A carga de ${conf.c.carga.entregador_nome} vai para a rota com ${n} ${n === 1 ? "parada" : "paradas"}. O entregador passa a registrar as entregas.`, rotulo: "Sair para a rota", perigo: false };
    return { titulo: "Desfazer esta entrega?", corpo: `Estorna o recebimento de ${brl(conf.c.parada.valor_recebido)}, se houve, e devolve a venda à situação anterior. A parada volta para a rota.`, rotulo: "Desfazer", perigo: true };
  })();

  const confirmar = conf && textosConf && (
    <Modal
      open
      onClose={() => setConf(null)}
      title={textosConf.titulo}
      footer={
        <>
          <button className="btn ghost" onClick={() => setConf(null)}>Cancelar</button>
          <button className={`btn ${textosConf.perigo ? "danger" : "primary"}`} autoFocus onClick={() => void executarConf()} data-testid="confirmar-mover">{textosConf.rotulo}</button>
        </>
      }
    >
      <p style={{ margin: 0, color: "var(--text-2)" }}>{textosConf.corpo}</p>
      <p className="muted" style={{ margin: "12px 0 0", fontSize: 12.5 }}>Equivale a fazer pela carga.</p>
    </Modal>
  );

  const modais = (
    <>
      {sheetMover}
      {confirmar}
      {prova && <ProvaForm c={prova} onFechar={() => setProva(null)} onConfirmar={async (corpo) => { const c = prova; const ok = await rodar(c, () => api.call(api.client.POST("/entregas/{id}/paradas/{parada_id}/entregar", { ...path(c), body: corpo })), "Entrega registrada"); if (ok) setProva(null); }} />}
      {falha && <FalhaForm c={falha} onFechar={() => setFalha(null)} onConfirmar={async (corpo) => { const c = falha; const ok = await rodar(c, () => api.call(api.client.POST("/entregas/{id}/paradas/{parada_id}/nao-entregue", { ...path(c), body: corpo })), "Registrado: a mercadoria será devolvida"); if (ok) setFalha(null); }} />}
    </>
  );

  if (celular) {
    const rs = porColuna(abaAtual);
    const atual = COLUNAS.find((k) => k.id === abaAtual)!;
    return (
      <div data-testid="quadro-entregas" id="quadro-celular">
        {avisoCarregando}
        <div className="sit-tabs" role="tablist" aria-label="Situação da entrega" {...abas.lista}>
          {COLUNAS.map((k) => (
            <button key={k.id} role="tab" aria-selected={k.id === abaAtual} onClick={() => setAba(k.id)} {...abas.aba(k.id)}>
              <span className={`sit-${k.cor}`} style={{ background: "none" }}><i className="sit-dot" /></span>
              {k.nome}
              {travadaCol(k.id) && <Lock className="ic sm" />}
              <span className="n num">{porColuna(k.id).length}</span>
            </button>
          ))}
        </div>
        {travadaCol(abaAtual) && msgTravada}
        <div className="lst-m" {...abas.painel}>{rs.length ? rs.map((c) => cartao(c, true)) : <div className="kc-vazio">{carregando ? <TextoCarregando /> : atual.vazio}</div>}</div>
        {aviso}
        {modais}
      </div>
    );
  }

  return (
    <div data-testid="quadro-entregas">
      {avisoCarregando}
      <div className="board" ref={trilha} id="quadro-trilha">
        {COLUNAS.map((k) => {
          const rs = porColuna(k.id);
          return (
            <section key={k.id} className={`col ${arr && alvo === k.id && k.id !== arr.item.col ? "alvo" : ""}`} data-col={k.id} aria-label={k.nome} data-testid={`coluna-${k.nome}`}>
              <header className="col-h">
                <span className={`sit-${k.cor}`} style={{ background: "none" }}><i className="sit-dot" /></span>
                <h3>
                  {k.nome}
                  {travadaCol(k.id) && <span className="lk" title="Seu perfil não pode mover cartões para esta coluna" data-testid="coluna-travada"><Lock className="ic sm" /></span>}
                </h3>
                <span className="n num">{rs.length}</span>
              </header>
              {travadaCol(k.id) && msgTravada}
              <div className="cards">{rs.length ? rs.map((c) => cartao(c, false)) : <div className="kc-vazio">{carregando ? <TextoCarregando /> : k.vazio}</div>}</div>
            </section>
          );
        })}
      </div>
      {aviso}
      {arr && (
        <div ref={voo} className="kc voando" style={{ width: arr.w }} aria-hidden="true">
          <Conteudo c={arr.item} />
        </div>
      )}
      {modais}
    </div>
  );
}

type CorpoEntregar = Schemas["EntregarParadaInput"];
type CorpoFalha = Schemas["NaoEntregueEntregaInput"];

/** A prova de entrega: obrigatória (foto ou assinatura, e quem recebeu), como no aparelho do entregador. */
function ProvaForm({ c, onFechar, onConfirmar }: { c: CartaoEntrega; onFechar: () => void; onConfirmar: (b: CorpoEntregar) => Promise<void> }) {
  const prova = useProvaEntrega(c.parada.a_receber);
  const enviar = () => prova.confirmar(({ forma, valor, ...dados }) => onConfirmar({ ...dados, forma_recebimento: forma, valor_recebido: valor, em: new Date().toISOString() }));
  return (
    <Modal
      open
      onClose={() => !prova.salvando && onFechar()}
      title={`Entrega da venda nº ${c.parada.numero_venda}`}
      footer={
        <>
          <button className="btn" onClick={onFechar} disabled={prova.salvando}>Cancelar</button>
          <ConfirmarProva prova={prova} onClick={() => void enviar()} />
        </>
      }
    >
      <div className="ent-q-prova" data-testid="prova">
        <p className="ent-sub" style={{ margin: 0 }}>{c.parada.cliente_nome} · {c.parada.endereco || "sem endereço"}. A prova (foto ou assinatura) é obrigatória.</p>
        <CamposProva prova={prova} variante="quadro" />
      </div>
    </Modal>
  );
}

/** «Não entregue»: o motivo é obrigatório; no quadro a mercadoria sempre volta (tentar de novo hoje fica nas ações da carga). */
function FalhaForm({ c, onFechar, onConfirmar }: { c: CartaoEntrega; onFechar: () => void; onConfirmar: (b: CorpoFalha) => Promise<void> }) {
  const [motivo, setMotivo] = useState("");
  const [salvando, setSalvando] = useState(false);
  const cancelado = useRef(false);
  const enviar = async () => {
    if (!motivo || salvando) return;
    setSalvando(true);
    try {
      await onConfirmar({ motivo, depois: "voltar", em: new Date().toISOString() });
    } finally {
      if (!cancelado.current) setSalvando(false);
    }
  };
  return (
    <Modal
      open
      onClose={() => !salvando && onFechar()}
      title={`Não entregue: venda nº ${c.parada.numero_venda}`}
      footer={
        <>
          <button className="btn" onClick={onFechar} disabled={salvando}>Cancelar</button>
          <button className="btn primary" disabled={!motivo || salvando} onClick={() => void enviar()} data-testid="falhou-registrar">Registrar</button>
        </>
      }
    >
      <div className="ent-q-prova" data-testid="falhou">
        <p className="ent-rot" style={{ margin: 0 }}>Descrição do problema</p>
        <div className="eq-chips" role="group" aria-label="Motivo">
          {MOTIVOS_NAO_ENTREGUE.map((m) => <button key={m} type="button" className={`eq-chip ${motivo === m ? "on" : ""}`} aria-pressed={motivo === m} onClick={() => setMotivo(m)}>{m}</button>)}
        </div>
        <p className="ent-sub" style={{ margin: 0 }}>A mercadoria retorna com o entregador e a venda fica disponível para uma próxima carga.</p>
      </div>
    </Modal>
  );
}

export default EntregasQuadro;
