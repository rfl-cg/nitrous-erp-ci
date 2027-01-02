// YT-06: quadro (kanban) dos pedidos, segunda visão da lista de Vendas e de Orçamentos (design/quadro-pedidos-preview.html).
// Arrastar usa eventos de ponteiro (sem biblioteca) e só anima transform e opacity. A troca de situação é a da lista (`trocar`).
import type { Schemas } from "@nitrous/api-client";
import { ArrowsLeftRight, Check, Coins, DotsThreeVertical, Envelope, Eye, Lock, Package, Receipt } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useRealce } from "../../lib/realce";
import { brl } from "../../lib/format";
import { useModoUI } from "../../shell/modo-ui";
import { useMe } from "../../lib/session";
import { Modal, Popover, type ToastAcao } from "../../ui/ui";
import { radiosTeclado, useAbasTeclado } from "../../ui/useAbasTeclado";
import { dataBRd, ETAPA, type Etapa, type Pedido } from "./comum";
import "./quadro.css";
import { useArrastar } from "./quadro-arrastar";

type Resumo = Schemas["PedidoResumo"];
type Situacao = Schemas["SituacaoPedido"];
export type TrocarSituacao = (r: Resumo, situacaoId: string, acao?: (p: Pedido) => ToastAcao | undefined) => Promise<Pedido | null>;

/** O que a situação faz sozinha ao receber o documento (a confirmação lista isto). */
function automacoes(s: Situacao, etapa: Etapa): { icone: ReactNode; titulo: string; detalhe: string }[] {
  const a: { icone: ReactNode; titulo: string; detalhe: string }[] = [];
  if (etapa === "venda") {
    if (s.lanca_estoque) a.push({ icone: <Package className="ic" />, titulo: "Baixa o estoque", detalhe: "Os itens saem do estoque da loja." });
    if (s.lanca_financeiro) a.push({ icone: <Coins className="ic" />, titulo: "Lança as parcelas em Contas a receber", detalhe: "Como na alteração de situação pela lista." });
  }
  if (s.enviar_mensagem) a.push({ icone: <Envelope className="ic" />, titulo: "Envia a mensagem ao cliente", detalhe: "Por e-mail, com o modelo da situação." });
  if (etapa === "venda") {
    if (s.nota_produto === "gerar" || s.nota_produto === "emitir") a.push({ icone: <Receipt className="ic" />, titulo: s.nota_produto === "emitir" ? "Emite a NF-e" : "Gera o rascunho da NF-e", detalhe: "Como na alteração de situação pela lista." });
    if (s.nota_servico === "gerar" || s.nota_servico === "emitir") a.push({ icone: <Receipt className="ic" />, titulo: s.nota_servico === "emitir" ? "Emite a NFS-e" : "Gera o rascunho da NFS-e", detalhe: "Como na alteração de situação pela lista." });
  }
  return a;
}

const nomeCliente = (r: Resumo) => r.cliente_nome || "Consumidor";

function Conteudo({ r, etapa, mostrarLoja }: { r: Resumo; etapa: Etapa; mostrarLoja?: boolean }) {
  return (
    <>
      <div className="l1">
        <b>nº {r.numero}</b>
        <span>{dataBRd(r.data)}</span>
      </div>
      <div className="cli">{nomeCliente(r)}</div>
      {mostrarLoja && <div className="loja">{r.loja_nome}</div>}
      <div className="l3">
        <span className="val num">{brl(r.total)}</span>
        <span className="vend">{r.vendedor_nome || ""}</span>
      </div>
      {etapa === "orcamento" && r.vencido && <span className="pill-t vencido" style={{ justifySelf: "start" }}>Vencido</span>}
    </>
  );
}

function Quadro({ etapa, mostrarLoja, itens, total, situacoes, sitFiltro, trocar, podeEditar }: { etapa: Etapa; mostrarLoja?: boolean; itens: Resumo[]; total: number; situacoes: Situacao[]; sitFiltro: string; trocar: TrocarSituacao; podeEditar: boolean }) {
  const E = ETAPA[etapa];
  const nav = useNavigate();
  const modo = useModoUI();
  const celular = modo === "celular";
  const grupo = useMe().data?.grupo_id;
  // movimentos ainda não confirmados pela lista: o cartão já aparece na coluna nova (ok = o servidor aceitou)
  const [otimista, setOtimista] = useState<Record<string, { para: string; ok: boolean }>>({});
  const [chegou, setChegou] = useRealce<string | null>(null, 460);
  const [pedido, setPedido] = useState<{ r: Resumo; para: Situacao } | null>(null);
  const [mover, setMover] = useState<Resumo | null>(null);
  const [aba, setAba] = useState("");
  const [movendo, setMovendo] = useState(false);

  // a lista atualizou: os movimentos aceitos já valem de verdade
  // (só quando a lista já mostra a situação nova: uma busca que começou antes da troca não desfaz o movimento)
  useEffect(
    () => setOtimista((o) => (Object.entries(o).some(([id, x]) => x.ok && itens.find((r) => r.id === id)?.situacao.id === x.para) ? Object.fromEntries(Object.entries(o).filter(([id, x]) => !(x.ok && itens.find((r) => r.id === id)?.situacao.id === x.para))) : o)),
    [itens],
  );
  const soltarOtimista = (id: string) => setOtimista((o) => { const { [id]: _, ...resto } = o; return resto; });
  // segurança: se a lista nunca mostrar a situação esperada (ex.: outra pessoa mexeu), o movimento local some depois de um tempo
  const reservas = useRef(new Map<string, number>());
  const agendarSoltar = (id: string) => {
    window.clearTimeout(reservas.current.get(id));
    reservas.current.set(id, window.setTimeout(() => { reservas.current.delete(id); soltarOtimista(id); }, 8000));
  };
  useEffect(() => () => reservas.current.forEach((t) => window.clearTimeout(t)), []);

  const colunas = useMemo(() => situacoes.filter((s) => s.exibir_listagem || s.id === sitFiltro), [situacoes, sitFiltro]);
  const sitDe = (r: Resumo) => otimista[r.id]?.para ?? r.situacao.id;
  const bloqueada = (s: Situacao) => !!grupo && s.grupos_bloqueados.includes(grupo);
  const doSit = (id: string) => situacoes.find((s) => s.id === id);
  const motivoFixo = (r: Resumo): string => {
    if (!podeEditar) return "Você não tem permissão para alterar a situação.";
    if (etapa === "orcamento" && r.etapa === "venda") return `Este orçamento já foi convertido na venda nº ${r.numero_venda}.`;
    const s = doSit(sitDe(r));
    if (s && bloqueada(s)) return `Seu grupo não pode alterar a situação de documentos em ${s.nome}.`;
    return "";
  };

  const executar = async (r: Resumo, para: Situacao) => {
    const de = doSit(sitDe(r));
    setOtimista((o) => ({ ...o, [r.id]: { para: para.id, ok: false } }));
    setChegou(r.id);
    // «Desfazer» só quando nenhuma das duas situações age sozinha (senão voltar dispararia outra automação)
    const semAuto = !!de && automacoes(para, etapa).length === 0 && automacoes(de, etapa).length === 0 && !para.sugere_venda_id && !bloqueada(para);
    const p = await trocar(r, para.id, semAuto ? (nova) => ({ rotulo: "Desfazer", duracaoMs: 8000, aoTocar: () => {
      // o cartão volta para a situação de origem e fica lá até a lista confirmar (sem piscar)
      setOtimista((o) => ({ ...o, [r.id]: { para: de!.id, ok: true } }));
      agendarSoltar(r.id);
      void trocar({ ...r, situacao: { ...r.situacao, id: para.id }, atualizado_em: nova.atualizado_em }, de!.id).then((d) => d || soltarOtimista(r.id));
    } }) : undefined);
    if (p) agendarSoltar(r.id);
    setOtimista((o) => {
      if (p) return { ...o, [r.id]: { para: para.id, ok: true } };
      const { [r.id]: _, ...resto } = o;
      return resto;
    });
  };
  const pedir = (r: Resumo, paraId: string) => {
    const para = doSit(paraId);
    if (!para || paraId === sitDe(r)) return;
    if (automacoes(para, etapa).length > 0) setPedido({ r, para });
    else void executar(r, para);
  };

  // ---------- arrastar ----------
  const { arr, alvo, voo, trilha, soltou, aoPressionar } = useArrastar<Resumo>({ travado: motivoFixo, colunaDe: sitDe, aoSoltar: (r, para) => pedir(r, para) });

  const abrir = (r: Resumo) => nav({ to: `${E.rota}/$id`, params: { id: r.id } });
  const noCartao = (r: Resumo) => {
    if (soltou.current) return;
    void abrir(r);
  };

  const porColuna = (id: string) => itens.filter((r) => sitDe(r) === id);
  const totalDe = (rs: Resumo[]) => rs.reduce((a, r) => a + Number(r.total), 0);
  const abaAtual = colunas.some((s) => s.id === aba) ? aba : (colunas[0]?.id ?? "");
  const abas = useAbasTeclado(colunas.map((s) => s.id), abaAtual, true);

  const cartao = (r: Resumo, movel: boolean) => {
    const fixo = motivoFixo(r);
    const s = doSit(sitDe(r));
    return (
      <article
        key={r.id}
        className={`kc ${fixo ? "" : "arrastavel"} ${arr?.item.id === r.id ? "fantasma" : ""} ${chegou === r.id ? "chegou" : ""}`}
        data-id={r.id}
        data-testid="cartao-pedido"
        tabIndex={0}
        aria-roledescription={fixo ? undefined : "cartão arrastável"}
        aria-label={`${E.Nome} nº ${r.numero}, ${mostrarLoja ? `${r.loja_nome}, ` : ""}${nomeCliente(r)}, ${brl(r.total)}, ${s?.nome ?? ""}`}
        title={fixo || undefined}
        onPointerDown={movel ? undefined : (e) => aoPressionar(e, r)}
        onContextMenu={(e) => e.preventDefault()}
        onClick={(e) => !(e.target as HTMLElement).closest("button,a,.pop") && noCartao(r)}
        onKeyDown={(e) => e.key === "Enter" && e.target === e.currentTarget && abrir(r)}
      >
        <Conteudo r={r} etapa={etapa} mostrarLoja={mostrarLoja} />
        {movel ? (
          !fixo && (
            <button className="btn sm mover" onClick={() => setMover(r)} data-testid="mover-para" aria-label={mostrarLoja ? `Mover para… (nº ${r.numero}, loja ${r.loja_nome})` : undefined}>
              <ArrowsLeftRight className="ic" />
              Mover para…
            </button>
          )
        ) : (
          <Popover
            align="right"
            trigger={({ toggle, ref, open }) => (
              <button ref={ref} className="icon-btn mn" onClick={toggle} aria-expanded={open} aria-label={`Ações do nº ${r.numero}${mostrarLoja ? `, loja ${r.loja_nome}` : ""}`}>
                <DotsThreeVertical className="ic" />
              </button>
            )}
          >
            {(close) => (
              <>
                <button className="it" onClick={() => (close(), abrir(r))}>
                  <Eye className="ic" />
                  {etapa === "orcamento" ? "Ver proposta" : "Ver venda"}
                </button>
                {!fixo && (
                  <>
                    <div className="sep" />
                    <div className="it muted" style={{ cursor: "default" }}>Mover para…</div>
                    {colunas.map((c) => (
                      <button key={c.id} className="it" disabled={c.id === sitDe(r)} onClick={() => (close(), pedir(r, c.id))} data-testid={`mover-${c.nome}`}>
                        <span className={`sit-${c.cor}`} style={{ background: "none" }}><i className="sit-dot" /></span>
                        {c.nome}
                        {c.id === sitDe(r) && <Check className="ic" style={{ marginLeft: "auto" }} />}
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

  const cabecalho = (s: Situacao, rs: Resumo[]) => (
    <header className="col-h">
      <span className={`sit-${s.cor}`} style={{ background: "none" }}><i className="sit-dot" /></span>
      <h3>
        {s.nome}
        {bloqueada(s) && <span className="lk" title="Seu grupo não pode alterar a situação de documentos aqui" data-testid="coluna-travada"><Lock className="ic sm" /></span>}
      </h3>
      <span className="n num">{rs.length}</span>
      <span className="tot num">{brl(totalDe(rs))}</span>
    </header>
  );

  const aviso = total > itens.length && (
    <p className="quadro-nota">
      Mostrando {itens.length} de {total}. Refine a busca ou o período para ver os demais.
    </p>
  );

  const sheetMover = mover && (
    <Modal open onClose={() => setMover(null)} title={`Mover nº ${mover.numero} para…`}>
      <div className="opc" role="radiogroup" {...radiosTeclado(true)}>
        {colunas.map((s) => {
          const atual = s.id === sitDe(mover);
          return (
            <button key={s.id} role="radio" aria-checked={atual} className={atual ? "atual" : ""} onClick={() => { const r = mover; setMover(null); if (!atual) pedir(r, s.id); }}>
              <span className={`sit-${s.cor}`} style={{ background: "none" }}><i className="sit-dot" /></span>
              <span>
                {s.nome}
                {automacoes(s, etapa).length > 0 && <small>Ação automática: exige confirmação</small>}
              </span>
              {atual && <Check className="ic r" />}
            </button>
          );
        })}
      </div>
    </Modal>
  );

  const confirmar = pedido && (
    <Modal
      open
      onClose={() => !movendo && setPedido(null)}
      title={`Mover ${E.nome} nº ${pedido.r.numero} para ${pedido.para.nome}?`}
      footer={
        <>
          <button className="btn ghost" onClick={() => setPedido(null)} disabled={movendo}>Cancelar</button>
          <button
            className="btn primary"
            autoFocus
            disabled={movendo}
            data-testid="confirmar-mover"
            onClick={async () => {
              setMovendo(true);
              const { r, para } = pedido;
              setPedido(null);
              setMovendo(false);
              await executar(r, para);
            }}
          >
            Mover para {pedido.para.nome}
          </button>
        </>
      }
    >
      <p style={{ margin: 0, color: "var(--text-2)" }}>
        Ao entrar em <b style={{ color: "var(--text)" }}>{pedido.para.nome}</b>, o sistema faz automaticamente:
      </p>
      <ul className="auto-l">
        {automacoes(pedido.para, etapa).map((a) => (
          <li key={a.titulo}>
            <span className="wi">{a.icone}</span>
            <b style={{ fontWeight: 600 }}>{a.titulo}</b>
            <small>{a.detalhe}</small>
          </li>
        ))}
      </ul>
      <p className="muted" style={{ margin: "12px 0 0", fontSize: 12.5 }}>Equivale a alterar a situação pela lista.</p>
    </Modal>
  );

  if (celular) {
    const atual = colunas.find((s) => s.id === abaAtual);
    const rs = atual ? porColuna(atual.id) : [];
    return (
      <div data-testid="quadro" id="quadro-celular">
        <div className="sit-tabs" role="tablist" aria-label="Situações" {...abas.lista}>
          {colunas.map((s) => (
            <button key={s.id} role="tab" aria-selected={s.id === abaAtual} onClick={() => setAba(s.id)} {...abas.aba(s.id)}>
              <span className={`sit-${s.cor}`} style={{ background: "none" }}><i className="sit-dot" /></span>
              {s.nome}
              {bloqueada(s) && <Lock className="ic sm" />}
              <span className="n num">{porColuna(s.id).length}</span>
            </button>
          ))}
        </div>
        <div className="tot-m">
          <span>{rs.length} {rs.length === 1 ? E.nome : E.plural.toLowerCase()}</span>
          <b className="num" style={{ color: "var(--text)" }}>{brl(totalDe(rs))}</b>
        </div>
        {atual && bloqueada(atual) && (
          <p className="col-msg">
            <Lock className="ic sm" />
            <span>Seu grupo não pode alterar a situação de documentos aqui.</span>
          </p>
        )}
        <div className="lst-m" {...abas.painel}>{rs.length ? rs.map((r) => cartao(r, true)) : <div className="kc-vazio">Nenhum documento em {atual?.nome}.</div>}</div>
        {aviso}
        {sheetMover}
        {confirmar}
      </div>
    );
  }

  return (
    <div data-testid="quadro">
      <div className="board" ref={trilha} id="quadro-trilha">
        {colunas.map((s) => {
          const rs = porColuna(s.id);
          return (
            <section key={s.id} className={`col ${arr && alvo === s.id && s.id !== sitDe(arr.item) ? "alvo" : ""}`} data-col={s.id} aria-label={s.nome} data-testid={`coluna-${s.nome}`}>
              {cabecalho(s, rs)}
              {bloqueada(s) && (
                <p className="col-msg">
                  <Lock className="ic sm" />
                  <span>Seu grupo não pode alterar a situação de documentos aqui.</span>
                </p>
              )}
              <div className="cards">{rs.length ? rs.map((r) => cartao(r, false)) : <div className="kc-vazio">Nenhum documento aqui.<br />Arraste um cartão para cá.</div>}</div>
            </section>
          );
        })}
      </div>
      {aviso}
      {arr && (
        <div ref={voo} className="kc voando" style={{ width: arr.w }} aria-hidden="true">
          <Conteudo r={arr.item} etapa={etapa} mostrarLoja={mostrarLoja} />
        </div>
      )}
      {confirmar}
    </div>
  );
}

export default Quadro;
