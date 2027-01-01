// CO-01: catálogo FIXO de cartões da conversa (design/conversa-opera-preview.html). O servidor manda tipo + dados; aqui só há um
// componente por tipo (nada de HTML vindo do modelo). Carregado sob demanda junto do painel.
import { ArrowRight, ArrowCounterClockwise, Check, Minus, Package, Plus, ShieldCheck, ShoppingCart, Warning, X } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import type { Schemas } from "@nitrous/api-client";
import { FotoProduto } from "../../ui/FotoProduto";
import { Spinner } from "../../ui/ui";
import { parseNum } from "../../lib/numeros";
import { LinhaProduto } from "../../ui/LinhaProduto";

export type Cartao = Schemas["Cartao"];
export type Toque = Schemas["Toque"];

// ativo: este é o último grupo de cartões da conversa. vivoAberto: o pedido vivo (vendas) ainda aceita toques; os cartões dos outros módulos
// (CO-02: acao, escolha com «dados», sucesso) não dependem dele.
type Props = { cartoes: Cartao[]; aoToque: (t: Toque) => void; aoFalar: (texto: string) => void; aoCodigo: (codigo: string) => void; ocupado?: boolean; ativo: boolean; vivoAberto?: boolean };

function Produtos({ c, aoToque, bloq }: { c: Cartao; aoToque: Props["aoToque"]; bloq: boolean }) {
  return (
    <div className="cv-grid" data-testid="cartao-produtos">
      {(c.produtos ?? []).map((p) => (
        <div className="cv-prod" key={p.item_id}>
          <FotoProduto id={p.foto_id} nome={p.nome} w={160} />
          <b>{p.nome}</b>
          <span className="num pr">{p.preco}</span>
          <span className={`tag ${p.sem_estoque ? "wr" : "ok"}`}>{p.sem_estoque ? "sem estoque" : p.estoque}</span>
          <div className="cv-acts">
            <button type="button" className="btn sm" disabled={bloq} onClick={() => aoToque({ tipo: "adicionar", item_id: p.item_id })} aria-label={`Adicionar ${p.nome}`}><Plus className="ic" />Adicionar</button>
            {p.embalagens.map((e) => (
              <button type="button" className="btn sm" key={e.id} disabled={bloq} onClick={() => aoToque({ tipo: "adicionar", item_id: p.item_id, embalagem_id: e.id })} title={`${e.nome} (com ${e.fator}) ${e.preco}`} aria-label={`Adicionar uma ${e.nome} de ${p.nome}`}>+ {e.sigla}</button>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}

function Carrinho({ c, aoToque, bloq }: { c: Cartao; aoToque: Props["aoToque"]; bloq: boolean }) {
  const linhas = c.linhas ?? [];
  return (
    <div className="cv-lin" data-testid="cartao-carrinho">
      {linhas.length === 0 && <div className="fine">{c.texto ?? "Nenhum item ainda."}</div>}
      {linhas.length > 0 && (
        <ul className="lp-lista">
          {linhas.map((l) => {
            const q = parseNum(l.quantidade);
            return (
              <LinhaProduto
                key={`${l.indice}-${l.item_id}`}
                data-testid="cartao-linha"
                foto={l.foto_id}
                nome={l.nome}
                colunas={[
                  { titulo: "Preço", valor: l.valor_unit },
                  { titulo: "Total", valor: l.subtotal },
                ]}
                controle={
                  <div className="cv-qtd">
                    <div className="step" role="group" aria-label={`Quantidade de ${l.nome}`}>
                      <button type="button" className="icon-btn" disabled={bloq || q <= 1} onClick={() => aoToque({ tipo: "quantidade", linha: l.indice, quantidade: String(q - 1) })} aria-label="Diminuir"><Minus className="ic" /></button>
                      <span className="num" data-testid="linha-qtd">{l.quantidade}</span>
                      <button type="button" className="icon-btn" disabled={bloq} onClick={() => aoToque({ tipo: "quantidade", linha: l.indice, quantidade: String(q + 1) })} aria-label="Aumentar"><Plus className="ic" /></button>
                    </div>
                    <button type="button" className="icon-btn" disabled={bloq} onClick={() => aoToque({ tipo: "remover", linha: l.indice })} aria-label={`Remover ${l.nome}`}><X className="ic" /></button>
                  </div>
                }
              >
                {l.unidade && !/^un/i.test(l.unidade) ? <div className="lp-sec">Unidade: {l.unidade}</div> : null}
              </LinhaProduto>
            );
          })}
        </ul>
      )}
      {c.total && linhas.length > 0 && <div className="cv-tot"><span>Total</span><b className="num" data-testid="carrinho-total">{c.total}</b></div>}
    </div>
  );
}

function Condicoes({ c, aoCodigo, bloq }: { c: Cartao; aoCodigo: Props["aoCodigo"]; bloq: boolean }) {
  const k = c.condicoes!;
  const [codigo, setCodigo] = useState("");
  return (
    <div className="cv-cond" data-testid="cartao-condicoes">
      <div className="cv-kv"><span>Pagamento</span><b>{k.atual || "—"}</b></div>
      {k.desconto && <div className="cv-kv"><span>Desconto</span><b className="num">{k.desconto}</b></div>}
      {k.parcelas.map((p) => <div className="cv-kv" key={p.numero}><span>{p.numero}ª · {p.vencimento}</span><b className="num">{p.valor}</b></div>)}
      {k.aviso_alcada && (
        <div className="alert dan" role="alert" data-testid="aviso-alcada">
          <Warning className="ic" />
          <div>
            {k.aviso_alcada}
            {k.pedir_codigo_gerente && (
              <form className="cv-cod" onSubmit={(e) => { e.preventDefault(); if (codigo.trim()) { aoCodigo(codigo.trim()); setCodigo(""); } }}>
                <input type="password" inputMode="numeric" autoComplete="off" value={codigo} onChange={(e) => setCodigo(e.target.value)} aria-label="Código de gerente" placeholder="Código de gerente" />
                <button type="submit" className="btn sm" disabled={bloq || !codigo.trim()}>Liberar</button>
              </form>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

function ClienteC({ c, aoToque, aoFalar, bloq }: { c: Cartao; aoToque: Props["aoToque"]; aoFalar: Props["aoFalar"]; bloq: boolean }) {
  const k = c.cliente!;
  return (
    <div className="cv-cli" data-testid="cartao-cliente">
      <div className="cv-kv"><b>{k.nome}</b><span>{[k.documento, k.cidade].filter(Boolean).join(" · ")}</span></div>
      {k.saldo_aberto && <div className={`cv-kv ${k.devendo ? "dev" : ""}`}><span>Saldo em aberto{k.limite ? ` (limite ${k.limite})` : ""}</span><b className="num">{k.saldo_aberto}</b></div>}
      {k.ultimo_pedido && <div className="cv-kv"><span>Último pedido</span><b>{k.ultimo_pedido}</b></div>}
      {k.costuma_levar.length > 0 && (
        <div className="cv-hab">
          <span className="fine">Compras recorrentes</span>
          <div className="cv-chips">
            {k.costuma_levar.map((h) => <button type="button" className="cv-chip" key={h.item_id} disabled={bloq} onClick={() => aoToque({ tipo: "adicionar", item_id: h.item_id })}>{h.nome}<small>{h.vezes} {h.vezes === 1 ? "vez" : "vezes"}</small></button>)}
          </div>
          <button type="button" className="btn sm" disabled={bloq} onClick={() => aoFalar("repete o último pedido")}><ShoppingCart className="ic" />Repetir o último pedido</button>
        </div>
      )}
    </div>
  );
}

// CO-02: proposta de uma escrita nos outros módulos. Só o toque em «Confirmar» (ou a palavra «confirmo» dita pela pessoa) grava.
const RISCO: Record<string, string> = { baixo: "risco baixo", medio: "risco médio", alto: "risco alto" };

function Acao({ c, aoToque, bloq, ocupado }: { c: Cartao; aoToque: Props["aoToque"]; bloq: boolean; ocupado: boolean }) {
  const a = c.acao;
  if (!a) return null;
  return (
    <div className="cv-acao" data-testid="cartao-acao" data-modulo={a.modulo}>
      <div className="cv-ah"><span className="tag wr">Aguardando confirmação</span><small>{RISCO[a.risco] ?? a.risco}</small></div>
      <div className="cv-dl">
        {a.linhas.map((l) => <div className="cv-kv" key={l.rotulo + l.valor}><span>{l.rotulo}</span><b>{l.valor}</b></div>)}
      </div>
      {a.avisos.map((x) => <div className="perm" key={x}><ShieldCheck className="ic" /><div>{x}</div></div>)}
      <div className="cv-acts">
        <button type="button" className="btn primary" disabled={bloq} onClick={() => aoToque({ tipo: "acao_confirmar", acao_id: a.id })} data-testid="acao-confirmar">{ocupado ? <Spinner label="Confirmando" /> : <Check className="ic" />}Confirmar</button>
        <button type="button" className="btn ghost" disabled={bloq} onClick={() => aoToque({ tipo: "acao_cancelar", acao_id: a.id })} data-testid="acao-cancelar">Cancelar</button>
      </div>
      <span className="fine">Nada é salvo antes de «Confirmar». Válido por 10 minutos.</span>
    </div>
  );
}

function Um({ c, p }: { c: Cartao; p: Props }) {
  const nav = useNavigate();
  const doModulo = c.tipo === "acao" || c.tipo === "sucesso" || (c.tipo === "escolha" && !!c.opcoes?.[0]?.dados);
  const bloq = !p.ativo || !!p.ocupado || (!doModulo && p.vivoAberto === false);
  switch (c.tipo) {
    case "produtos": return <Produtos c={c} aoToque={p.aoToque} bloq={bloq} />;
    case "escolha":
      return (
        <div className="cv-esc" data-testid="cartao-escolha">
          {c.texto && <div className="fine">{c.texto}</div>}
          <div className="cv-chips">
            {(c.opcoes ?? []).map((o, i) => (
              <button type="button" className="cv-chip" key={o.id} disabled={bloq} onClick={() => p.aoToque(o.dados ? { tipo: "modulo_escolher", opcao_id: o.id, dados: o.dados } : { tipo: "escolher", opcao_id: o.id })}><i>{i + 1}</i>{o.rotulo}{o.detalhe && <small>{o.detalhe}</small>}</button>
            ))}
          </div>
        </div>
      );
    case "acao": return <Acao c={c} aoToque={p.aoToque} bloq={bloq} ocupado={!!p.ocupado} />;
    case "carrinho": return <Carrinho c={c} aoToque={p.aoToque} bloq={bloq} />;
    case "cliente": return c.cliente ? <ClienteC c={c} aoToque={p.aoToque} aoFalar={p.aoFalar} bloq={bloq} /> : null;
    case "condicoes": return c.condicoes ? <Condicoes c={c} aoCodigo={p.aoCodigo} bloq={bloq} /> : null;
    case "resumo": return <Carrinho c={{ ...c, linhas: c.linhas ?? [] }} aoToque={() => undefined} bloq />;
    case "confirmacao":
      return (
        <div className="cv-conf" data-testid="cartao-confirmacao">
          <div className="perm"><ShieldCheck className="ic" /><div>{c.texto}</div></div>
          <div className="cv-acts">
            <button type="button" className="btn primary" disabled={bloq} onClick={() => p.aoToque({ tipo: "confirmar" })} data-testid="gerar-orcamento">{p.ocupado ? <Spinner label="Gerando" /> : <Check className="ic" />}Gerar orçamento</button>
            <button type="button" className="btn ghost" disabled={bloq} onClick={() => p.aoToque({ tipo: "cancelar" })}>Cancelar pedido</button>
          </div>
        </div>
      );
    case "sucesso":
      return (
        <div className="cv-ok" role="status" data-testid="cartao-sucesso">
          <span className="chk"><Check className="ic" weight="bold" /></span>
          <div><b>{c.titulo}</b><small>{c.texto}</small></div>
          {c.link && <button type="button" className="lnk" onClick={() => void nav({ to: c.link } as never)} data-testid="abrir-pedido">{c.passo_id ? "Abrir o registro" : "Abrir o pedido"}<ArrowRight className="ic" /></button>}
          {c.passo_id && <button type="button" className="btn sm ghost" disabled={bloq} onClick={() => p.aoToque({ tipo: "acao_desfazer", acao_id: c.passo_id })} data-testid="acao-desfazer"><ArrowCounterClockwise className="ic" />Desfazer</button>}
        </div>
      );
    default:
      return <div className="fine"><Package className="ic" />{c.titulo}</div>;
  }
}

const TITULOS: Record<string, string> = { produtos: "Produtos", escolha: "Seleção", carrinho: "Pedido em andamento", cliente: "Cliente", condicoes: "Condições", resumo: "Resumo do orçamento", confirmacao: "Gerar orçamento", sucesso: "Concluído", acao: "Confirmar ação" };

export default function Cartoes(p: Props) {
  return (
    <>
      {p.cartoes.map((c, i) => (
        <section className={`cv-c ${c.tipo}`} key={`${c.tipo}-${i}`} role="group" aria-label={c.titulo || TITULOS[c.tipo]} data-testid={`cv-${c.tipo}`}>
          {c.tipo !== "confirmacao" && c.tipo !== "sucesso" && c.tipo !== "escolha" && <h4>{c.titulo || TITULOS[c.tipo]}</h4>}
          <Um c={c} p={p} />
        </section>
      ))}
    </>
  );
}
