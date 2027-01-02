import { CaretDown, CaretRight, Check, Plus, ShoppingCart, Sparkle, Trash, User, Warning, X } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { useModoUI } from "../../shell/modo-ui";
import { brl } from "../../lib/format";
import { useCan } from "../../lib/session";
import { Empty, useConfirm } from "../../ui/ui";
import { juntar, LinhaProduto } from "../../ui/LinhaProduto";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { hoje } from "../vendas/comum";
import { entregarInicial } from "../vendas/inicial";
import { hojeISO } from "../../lib/datas";
import { saldoVendavel } from "./alternativas-regras";
import { subCampo, useCarrinho, type LinhaCampo } from "./carrinho";
import { AvisoRepeticao, ComecoPedido } from "./ComecoPedido";
import { Cheio, Economia, SeloPromo } from "./Promo";
import { EscolherCliente } from "./EscolherCliente";
import { Margem } from "./Margem";
import { PagamentoSheet } from "./Pagamento";
import { documentoDoPedido, PERM_ORCAR, PERM_VENDER_DIRETO } from "./documento";
import { condicaoDe, feitos, pagamentoResumo, parcelasDe, PASSOS, pendencia, type ChavePasso } from "./passos";
import { textoArmazemIndisponivel } from "../../lib/offline/armazem-erro";
import { useSemArmazem } from "../../lib/offline/use-sem-armazem";
import { faixaNaoGuardadoVisivel } from "./carrinho-gravacao";
import { useRegrasCampo } from "./regras";
import { Stepper } from "./Stepper";
import { resumoLotes } from "../estoque/loteComum";
import { useCasasQtd } from "./casas-qtd";
import { quantoDeixar } from "./quantidade-regras";
import { parseNum, virgula } from "../../lib/numeros";
import "./pedido.css";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import "./crm-campo-f2.css";


const PedidoCelular = lazy(() => import("./celular/PedidoCelular"));

/** Trilha dos 4 passos: toque num passo concluído volta a ele; os que ainda não chegaram ficam travados. */
export function Trilha({ passos, atual, onIr }: { passos: boolean[]; atual: number; onIr: (c: ChavePasso) => void }) {
  return (
    <ol className="cp-trilha" aria-label="Etapas do pedido" data-testid="campo-trilha">
      {PASSOS.map((p, i) => {
        const feito = passos[i];
        const agora = i === atual - 1;
        return (
          <li key={p.chave}>
            <button type="button" className={`cp-st ${feito ? "feito" : ""} ${agora ? "agora" : ""}`} disabled={!feito && !agora} aria-current={agora ? "step" : undefined} onClick={() => onIr(p.chave)} data-testid={`campo-passo-${p.chave}`}>
              <span className="cp-st-c">{feito ? <Check className="ic" weight="bold" /> : i + 1}</span>
              {p.nome}
            </button>
          </li>
        );
      })}
    </ol>
  );
}

/** Total, margem (só com permissão de custo) e o botão único «Passo N de 4: …», fixos acima da barra do campo. */
export function Rodape({ children, itens, unidades, total }: { children: React.ReactNode; itens: number; unidades: number; total: number }) {
  return (
    <div className="cp-sum" data-testid="campo-rodape">
      <div className="cp-sum-tot">
        <span>Total · {itens} {itens === 1 ? "item" : "itens"} · {virgula(String(unidades))} un</span>
        <b className="num" data-testid="campo-total">{brl(total)}</b>
      </div>
      {children}
    </div>
  );
}

export function LinhaPedido({ l, teto, onQtd, onDesc, onRemover }: { l: LinhaCampo; teto: number | null; onQtd: (q: number) => void; onDesc: (v: string) => void; onRemover: () => void }) {
  const q = parseNum(l.quantidade) || 0;
  const unit = parseNum(l.valor_unit) || 0;
  const bruto = q * unit;
  const liquido = subCampo(l);
  const estoque = saldoVendavel(l, hojeISO()); // ALT-01b: o mesmo saldo do catálogo; só o aviso muda
  const faltaEstoque = l.tipo === "produto" && q > estoque;
  const casas = useCasasQtd();
  const deixar = faltaEstoque ? quantoDeixar(estoque, casas) : 0;
  const nome = l.variacao ? `${l.nome} ${l.variacao}` : l.nome;
  const tabela = l.precos.find((p) => p.tabela_id === l.tabela_id)?.nome;
  const digitado = l.desconto_tipo === "percentual" ? l.desconto : "";
  const mudou = (v: string) => {
    const t = v.replace(/[^\d,]/g, "");
    const n = parseNum(t);
    onDesc(Number.isFinite(n) && teto !== null && n > teto ? virgula(String(teto)) : Number.isFinite(n) && n > 100 ? "100" : t);
  };
  return (
    <LinhaProduto
      className="cp-ln lp-com-controle"
      data-testid="campo-linha"
      foto={l.foto_id}
      nome={<b>{nome}</b>}
      secundaria={juntar(<span className="mono">{l.codigo}</span>, tabela)}
      colunas={[
        { titulo: "Quantidade", valor: <Stepper nome={nome} unidade={l.unidade} valor={q} onMenos={() => onQtd(q - 1)} onMais={() => onQtd(q + 1)} onDigitar={onQtd} /> },
        { titulo: "Preço", valor: brl(unit) },
        { titulo: "Total", valor: <>{liquido < bruto - 0.004 && <Cheio de={bruto} />}{brl(liquido)}</> },
      ]}
    >
      <button type="button" className="cp-ib-rm" aria-label={`Remover ${nome}`} onClick={onRemover}>
        <Trash className="ic" />
      </button>
      <SeloPromo origem={l.promo?.origem} />
      {/* CEL-05: o lote escolhido na folha do produto; sem escolha nada aparece */}
      {!!l.lotes?.length && <span className="cp-ln-lote">Lote: {resumoLotes(l.lotes)}</span>}
      {faltaEstoque && (
        <span className="cp-wn" data-testid="campo-linha-estoque">
          <Warning className="ic" />Quantidade solicitada: {virgula(String(q))}; em estoque: {virgula(String(estoque))}
        </span>
      )}
      {deixar > 0 && (
        <button type="button" className="btn cp-deixar" aria-label={`Manter ${virgula(String(deixar))} de ${nome}`} onClick={() => onQtd(deixar)} data-testid="campo-deixar">Manter {virgula(String(deixar))}</button>
      )}
      <div className="cp-ln-c">
        <span className="cp-ln-lb" aria-hidden>Desconto</span>
        <label className="cp-pct">
          <input inputMode="decimal" value={digitado} placeholder="0" onChange={(e) => mudou(e.target.value)} aria-label={`Desconto % de ${nome}`} autoComplete="off" />
          <span aria-hidden>%</span>
        </label>
      </div>
    </LinhaProduto>
  );
}

/** «Ver formulário completo»: leva o pedido para o orçamento do escritório, com o que já foi preenchido. */
export function useFormularioCompleto() {
  const c = useCarrinho();
  const nav = useNavigate();
  const can = useCan();
  return () => {
    const pag = c.pagamento;
    entregarInicial({
      cliente: c.cliente ? { id: c.cliente.id, nome: c.cliente.nome } : null,
      linhas: c.linhas,
      desconto: c.desconto,
      desconto_tipo: c.descontoTipo,
      observacoes: c.observacoes,
      frete: c.frete,
      cupom: c.cupom,
      observacoes_internas: c.observacoesInternas,
      pagamento: pag?.confirmado
        ? { condicao: condicaoDe(pag), parcelas: parcelasDe(pag, c.totalFinal, hoje()).map((p) => ({ vencimento: p.vencimento, valor: p.valor, forma_id: p.forma_id, observacao: "" })) }
        : { condicao: "avista", parcelas: [] },
    });
    const documento = documentoDoPedido(c.documento, { orcar: can(PERM_ORCAR), vender: can(PERM_VENDER_DIRETO) });
    void nav({ to: documento === "venda" ? "/vendas/novo" : "/orcamentos/novo", search: { de: "campo" } as never });
  };
}

/** «Mais opções»: desconto geral (com o teto do perfil) e observações. */
export function CamposDoPedido() {
  const c = useCarrinho();
  const regras = useRegrasCampo();
  const teto = regras.descontoMax;
  return (
    <>
      <div className="cp-fld">
        <label htmlFor="cp-desc-geral">Desconto no pedido</label>
        <div className="cp-qrow">
          <input id="cp-desc-geral" inputMode="decimal" value={c.desconto} placeholder="0" aria-label="Desconto no pedido" autoComplete="off" data-testid="campo-desconto-geral"
            onChange={(e) => {
              const t = e.target.value.replace(/[^\d,]/g, "");
              const n = parseNum(t);
              const max = c.descontoTipo === "percentual" ? (teto !== null ? teto : 100) : Infinity;
              c.definirMais({ desconto: Number.isFinite(n) && n > max ? virgula(String(max)) : t });
            }} />
          <span className="cp-seg" role="radiogroup" aria-label="Tipo do desconto" {...radiosTeclado(!!c.desconto)}>
            <button type="button" role="radio" aria-checked={c.descontoTipo === "valor"} onClick={() => c.definirMais({ desconto_tipo: "valor", desconto: "" })}>R$</button>
            <button type="button" role="radio" aria-checked={c.descontoTipo === "percentual"} onClick={() => c.definirMais({ desconto_tipo: "percentual", desconto: "" })}>%</button>
          </span>
        </div>
        {teto === null && regras.erro ? (
          <ErroOpcoes q={regras.erro} oque="o teto de desconto do seu perfil" />
        ) : (
          <small>{teto !== null ? `Teto do seu perfil: ${virgula(String(teto))}%. Acima disso, exige o código do gerente.` : "Sem teto de desconto no seu perfil."}</small>
        )}
      </div>
      <div className="cp-fld">
        <label htmlFor="cp-obs">Observações</label>
        <textarea id="cp-obs" rows={3} value={c.observacoes} placeholder="Ex.: entregar pela manhã, falar com o Sr. João" onChange={(e) => c.definirMais({ observacoes: e.target.value })} />
      </div>
    </>
  );
}

/**
 * Pedido em andamento do Modo vendedor (VC-04), em 4 passos: cliente, produtos, pagamento e revisar. A trilha no topo e o
 * botão único do pé leem a mesma função (`pendencia`): o botão trava no primeiro passo que falta. Desconto, estoque e crédito
 * aparecem como aviso aqui e são conferidos de verdade pelo servidor na revisão (`POST /campo/conferir`).
 * `painel` (VC-11): o mesmo pedido fixo à direita do catálogo no tablet na horizontal; sem os atalhos de voltar ao catálogo.
 */
export function CampoPedido({ painel }: { painel?: boolean } = {}) {
  // CEL-05: no celular, cliente e pagamento são duas etapas; o computador e o tablet seguem com o pedido numa tela
  const celular = useModoUI() === "celular";
  return celular && !painel ? <Suspense fallback={<div className="cp-pg" />}><PedidoCelular /></Suspense> : <PedidoAmplo painel={painel} />;
}

function PedidoAmplo({ painel }: { painel?: boolean }) {
  const c = useCarrinho();
  const can = useCan();
  const nav = useNavigate();
  const { confirm, node } = useConfirm();
  const regras = useRegrasCampo();
  const semArmazem = useSemArmazem();
  const [clienteAberto, setClienteAberto] = useState(false);
  const [pagAberto, setPagAberto] = useState(false);
  const [mais, setMais] = useState(false);

  const formularioCompleto = useFormularioCompleto();
  if (!c.carregado) return <div className="cp-pg" />;

  const r = c.rascunho;
  const f = feitos(r);
  const falta = pendencia(r);
  const temLinhas = c.linhas.length > 0;
  const ir = (chave: ChavePasso) => {
    if (chave === "cliente") setClienteAberto(true);
    else if (chave === "produtos") void nav({ to: "/campo" });
    else if (chave === "pagamento") setPagAberto(true);
    else void nav({ to: "/campo/revisar" });
  };
  const descartar = async () => {
    if (await confirm("Descartar o pedido?", "O pedido em andamento será excluído deste aparelho.", "Descartar", true)) c.descartar();
  };
  const teto = regras.descontoMax;

  return (
    <div className={`cp-pg cp-pedido ${painel ? "cp-pedido-painel" : ""}`} data-testid="campo-pedido">
      <Trilha passos={f} atual={falta.passo} onIr={ir} />
      {faixaNaoGuardadoVisivel(c.naoGuardado, semArmazem) && (
        <div className="cp-strip w" role="status" data-testid="campo-pedido-nao-guardado">
          <Warning className="ic" />
          <span>{textoArmazemIndisponivel("o pedido")}</span>
        </div>
      )}
      {c.parado && (
        <div className="cp-aviso" role="status" data-testid="campo-parado">
          <b>Pedido sem alterações</b>
          <span>O pedido está salvo, mas sem alterações há mais de 8 horas.</span>
          <div className="cp-aviso-ac">
            <button type="button" className="btn primary" onClick={c.retomar}>Continuar este pedido</button>
            <button type="button" className="btn" onClick={() => void descartar()}>Descartar</button>
          </div>
        </div>
      )}

      <button type="button" className={`cp-cd ${c.cliente ? "" : "falta"}`} onClick={() => setClienteAberto(true)} data-testid="campo-cliente-card">
        <span className="cp-av" aria-hidden><User className="ic" /></span>
        <span className="cp-cd-t">
          <small>Cliente</small>
          <b>{c.cliente ? c.cliente.nome : "Toque para selecionar"}</b>
          {c.cliente && (c.cliente.documentoFormatado || c.cliente.cidade) && <small>{[c.cliente.documentoFormatado, c.cliente.cidade].filter(Boolean).join(" · ")}</small>}
        </span>
        <span className="cp-go">{c.cliente ? "Alterar" : "Selecionar"}<CaretRight className="ic" /></span>
      </button>

      {r?.repeticao && <AvisoRepeticao r={r.repeticao} onEntendi={() => c.definirRepeticao(undefined)} />}

      {c.cliente && temLinhas && (can("rotas.visitar") || can("rotas.ver")) && (
        <Link to="/campo/sugestao" className="sg-ped-link" data-testid="campo-sugestao-link"><Sparkle className="ic" />Sugestão de pedido para {c.cliente.nome}</Link>
      )}

      {c.cliente && !temLinhas ? <ComecoPedido cliente={c.cliente} painel={painel} /> : <h2 className="cp-lab">Produtos{temLinhas ? ` · ${c.itens} ${c.itens === 1 ? "item" : "itens"} · ${virgula(String(c.unidades))} un` : ""}</h2>}
      {temLinhas ? (
        <>
          <ul className="cp-linhas lp-lista" aria-label="Linhas do pedido">
            {c.linhas.map((l) => (
              <LinhaPedido key={l.item_id + l.variacao} l={l} teto={teto} onQtd={(q) => c.mudarQtd(l.item_id, l.variacao, q)} onDesc={(v) => c.mudarLinha(l.item_id, l.variacao, { desconto: v, desconto_tipo: "percentual" })} onRemover={() => c.mudarQtd(l.item_id, l.variacao, 0)} />
            ))}
          </ul>
          {teto !== null && (
            <p className="cp-nota">
              Teto de desconto do seu perfil: {virgula(String(teto))}%.{" "}
              {regras.saldoFlex !== null ? `Acima disso, o desconto é debitado do seu saldo flex (${brl(regras.saldoFlex)} na última sincronização; o sistema confere no envio); sem saldo, apenas com o código do gerente.` : "Acima disso, apenas com o código do gerente."}
            </p>
          )}
          {!painel && <Link to="/campo" className="cp-mais-prod" data-testid="campo-mais-produtos"><Plus className="ic" />Adicionar mais produtos</Link>}
        </>
      ) : c.cliente ? null : (
        <Empty icon={<ShoppingCart className="ic" />} title="Nenhum item no pedido" text={painel ? "Toque em + nos produtos ao lado para começar." : "Abra o catálogo e toque em + para começar."} action={painel ? undefined : <Link className="btn primary" to="/campo">Abrir o catálogo</Link>} />
      )}

      <button type="button" className={`cp-cd ${c.pagamento?.confirmado ? "" : "falta"}`} disabled={!temLinhas} onClick={() => setPagAberto(true)} data-testid="campo-pagamento-card">
        <span className="cp-cd-t">
          <small>Pagamento</small>
          <b>{c.pagamento?.confirmado ? pagamentoResumo(c.pagamento) : temLinhas ? "Toque para selecionar" : "Adicione produtos primeiro"}</b>
        </span>
        <span className="cp-go">{c.pagamento?.confirmado ? "Alterar" : "Selecionar"}<CaretRight className="ic" /></span>
      </button>

      <button type="button" className="cp-mais-op" aria-expanded={mais} onClick={() => setMais(!mais)} data-testid="campo-mais-opcoes">
        <span>Mais opções: desconto e observações</span>
        <CaretDown className="ic" style={{ transform: mais ? "rotate(180deg)" : undefined }} />
      </button>
      {mais && (
        <div className="cp-mais-box">
          <CamposDoPedido />
          <button type="button" className="cp-link" onClick={formularioCompleto} disabled={!temLinhas} data-testid="campo-formulario-completo">
            Ver formulário completo<CaretRight className="ic" />
          </button>
        </div>
      )}

      <button type="button" className="btn ghost danger cp-descartar" onClick={() => void descartar()} disabled={!r}>
        <X className="ic" />Descartar pedido
      </button>

      <Rodape itens={c.itens} unidades={c.unidades} total={c.totalFinal}>
        <Economia valor={c.economia} />
        <Margem linhas={c.linhas} totalFinal={c.totalFinal - c.freteValor} />
        <button type="button" className="btn primary cp-cta-pedido" onClick={() => ir(falta.chave)} data-testid="campo-passo-cta">
          Etapa {falta.passo} de 4: {falta.texto}<CaretRight className="ic" />
        </button>
      </Rodape>

      <EscolherCliente
        aberto={clienteAberto}
        onFechar={() => setClienteAberto(false)}
        selecionadoId={c.cliente?.id}
        onEscolher={(cl) => {
          c.definirCliente(cl);
          setClienteAberto(false);
        }}
      />
      <PagamentoSheet
        aberto={pagAberto}
        onFechar={() => setPagAberto(false)}
        total={c.totalFinal}
        atual={c.pagamento}
        onConfirmar={(p) => {
          c.definirPagamento(p);
          setPagAberto(false);
        }}
      />
      {node}
    </div>
  );
}
