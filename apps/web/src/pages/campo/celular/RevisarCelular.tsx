// `/campo/revisar` no celular (CEL-05): a revisão com os itens editáveis no lugar, «Alterar» em cliente e pagamento e a
// ação «Enviar pedido» no rodapé. Conferência, assinatura, rascunho e envio são os de sempre (`useRevisaoDoPedido`).
import { CloudSlash, DotsThree, ListChecks, PaperPlaneTilt, PenNib, Plus, ShoppingCart, Warning } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { radiosTeclado } from "../../../ui/useAbasTeclado";
import { dataCurta, hojeISO } from "../../../lib/datas";
import { brl } from "../../../lib/format";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha, FolhaDeAcoes } from "../../../ui/celular/Folha";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroOpcoes } from "../../../ui/ErroCarregar";
import { Empty, useToast } from "../../../ui/ui";
import { historicoAssentado } from "../../../ui/layers";
import { assinaturaAlterada, assinaturaValida, hashDocumento } from "../assinatura";
import { AssinaturaSheet } from "../AssinaturaSheet";
import { pedidosHojeFalharam } from "../cliente";
import { CreditoDoVendedor } from "../Credito";
import { numeroDoDocumento, type Documento } from "../documento";
import { planoQueFalta } from "../pagamento-regras";
import { Margem } from "../Margem";
import { fraseResumo, parcelasDe, type PagamentoCampo } from "../passos";
import { CamposDoPedido, useFormularioCompleto } from "../Pedido";
import { Economia } from "../Promo";
import { useRevisaoDoPedido } from "../Revisar";
import { CamposDoCelular } from "./CamposDoCelular";
import { abrirItens } from "./itens";
import { LinhasDoPedido } from "./LinhasDoPedido";
import { textoDaCondicao, usePrazoIndevido } from "./PagamentoCelular";
import { PedidoEnviado, type Envio } from "./PedidoEnviado";
import { contagemDeItens } from "./proximo";
import "../pedido.css";
import "./pedido-celular.css";

const DOCUMENTOS: { valor: Documento; nome: string }[] = [
  { valor: "orcamento", nome: "Orçamento" },
  { valor: "venda", nome: "Venda" },
];

/** «Pagamento hoje» ou «Vence em 05/01 e 04/02»; no cartão de crédito as parcelas não têm data. */
function vencimentosTexto(p: PagamentoCampo, total: number) {
  const hoje = hojeISO();
  const datas = parcelasDe(p, total, hoje).map((x) => x.vencimento);
  if (datas.every((d) => d <= hoje)) return "Pagamento hoje";
  if (p.forma_tipo === "cartao_credito") return datas.length === 1 ? "1 parcela" : `${datas.length} parcelas`;
  const curtas = datas.map((d) => dataCurta(d));
  if (curtas.length > 4) return `${curtas.length} parcelas, de ${curtas[0]} a ${curtas[curtas.length - 1]}`;
  return `Vence em ${curtas.length > 1 ? `${curtas.slice(0, -1).join(", ")} e ` : ""}${curtas[curtas.length - 1]}`;
}

export default function RevisarCelular() {
  const nav = useNavigate();
  const toast = useToast();
  const [envio, setEnvio] = useState<Envio | null>(null);
  const [opcoes, setOpcoes] = useState(false);
  const [acoes, setAcoes] = useState(false);
  const formularioCompleto = useFormularioCompleto();
  // recusa do envio: os pontos ficam no alto da tela, que pode estar fora da vista de quem tocou no rodapé
  const [recusas, setRecusas] = useState(0);
  const pontosRef = useRef<HTMLElement>(null);
  useEffect(() => {
    if (recusas) pontosRef.current?.scrollIntoView({ block: "center" });
  }, [recusas]);

  /** O que a tela «Pedido enviado» mostra, lido antes de o pedido em andamento ser limpo. */
  const resumo = (): Omit<Envio, "id" | "documento"> => {
    const r = rev.r!;
    return { cliente: r.cliente!.nome, clienteId: r.cliente!.id, telefone: r.cliente!.telefone, total: rev.c.totalFinal, itens: rev.c.itens, condicao: textoDaCondicao(r.pagamento!) };
  };
  const rev = useRevisaoDoPedido({
    enviado: (base, res, limpar) => {
      setEnvio({ ...resumo(), total: Number(res.pedido.total), documento: res.pedido.etapa, id: base.id, pedidoId: res.pedido.id, numero: numeroDoDocumento(res.pedido), aviso: res.aviso, aprovacao: !!res.pedido.aviso_aprovacao });
      limpar();
      if (res.aviso) toast(res.aviso, "erro");
    },
    recusado: () => {
      toast("Pedido não enviado: confira os pontos indicados na revisão", "erro");
      setRecusas((n) => n + 1);
    },
    naFila: (base, limpar) => {
      setEnvio({ ...resumo(), documento: base.documento ?? "orcamento", id: base.id });
      limpar();
    },
  });
  const { c, r, pronto, falta, cliente, regras, online, pontos, pedeCodigo, codigo, setCodigo, aplicarCodigo, conferido, pedidosHoje, ficha, assinando, setAssinando, enviando, salvar, assinar, enviar, documento, podeEscolherDocumento } = rev;

  const prazoIndevido = usePrazoIndevido();

  if (envio) return <PedidoEnviado e={envio} />;
  if (!c.carregado) return <div className="cp-pg" />;

  const carrinho = { rotulo: "Itens do pedido", icone: ShoppingCart, selo: c.itens, aoTocar: abrirItens };
  const topo = (subtitulo?: string) => <Topo titulo="Revisão do pedido" subtitulo={subtitulo} aoVoltar={() => void nav({ to: r ? "/campo/pedido" : "/campo" })} acoes={[carrinho]} />;
  if (!pronto || !r || prazoIndevido) {
    return (
      <Tela nome="campo-revisar" testid="campo-revisar" topo={topo()}>
        <Empty
          title="O pedido ainda não está pronto"
          text={!c.itens ? "Adicione produtos." : prazoIndevido ? "Ajuste o pagamento." : falta.chave === "cliente" ? "Selecione o cliente." : "Selecione o pagamento."}
          action={<Link className="btn primary" to={c.itens ? "/campo/pedido" : "/campo"}>{c.itens ? "Voltar ao pedido" : "Abrir o catálogo"}</Link>}
        />
      </Tela>
    );
  }

  const pag = r.pagamento!;
  const assinado = assinaturaValida(r) && !!r.assinatura;
  const venda = documento === "venda";
  const frase = fraseResumo(r, c.totalFinal);
  const faltaPlano = planoQueFalta(pag, c.totalFinal);

  return (
    <Tela
      nome="campo-revisar"
      testid="campo-revisar"
      topo={topo(cliente!.nome)}
      rodape={
        <RodapeTarefa
          resumo={{ rotulo: contagemDeItens(c.itens), valor: brl(c.totalFinal) }}
          acao={{ rotulo: venda ? "Registrar venda" : "Enviar pedido", icone: PaperPlaneTilt, aoTocar: enviar, carregando: enviando, rotuloCarregando: "Enviando", falta: faltaPlano ? { texto: "Revise o pagamento", ir: () => void nav({ to: "/campo/pedido" }) } : null }}
        >
          <button type="button" className="cel-topo-bt cc-mais-acoes" aria-label="Mais ações" aria-haspopup="dialog" onClick={() => setAcoes(true)} data-testid="campo-mais-acoes">
            <DotsThree aria-hidden="true" weight="bold" />
          </button>
        </RodapeTarefa>
      }
    >
      <div className="cp-pedido cc-revisao">
        <p className="cp-frase" data-testid="campo-frase">
          {frase.map((t, i) => (t.forte || t.destaque ? <b key={i} className={t.destaque ? "dst num" : undefined}>{t.t}</b> : <span key={i}>{t.t}</span>))}
        </p>

        {pontos.length > 0 ? (
          <section ref={pontosRef} className="cp-pts" aria-label="Pontos para conferir" data-testid="campo-pontos">
            <h2><Warning className="ic" />{pontos.length} {pontos.length === 1 ? "ponto" : "pontos"} para conferir</h2>
            <ul>
              {pontos.map((p) => (
                <li key={p.chave} data-testid="campo-ponto">
                  {p.forte && <b>{p.forte} </b>}
                  {p.texto}
                </li>
              ))}
            </ul>
            {pedeCodigo && (
              <form className="cp-cod" onSubmit={(e) => (e.preventDefault(), aplicarCodigo())}>
                <label>
                  Código do gerente
                  <input value={codigo} onChange={(e) => setCodigo(e.target.value)} type="password" inputMode="numeric" autoComplete="off" aria-label="Código do gerente" data-testid="campo-codigo-gerente" />
                </label>
                <button type="submit" className="btn" disabled={!codigo.trim()} data-testid="campo-codigo-aplicar">Aplicar código</button>
              </form>
            )}
          </section>
        ) : (
          <p className="cp-ok-msg" data-testid="campo-sem-pontos"><ListChecks className="ic" />{!online ? "Sem conexão: o sistema confere o pedido (preço, estoque, crédito e desconto) no envio." : conferido.isPending ? "Conferindo com o sistema…" : "Nenhuma pendência: o sistema aceitaria este pedido."}</p>
        )}

        {podeEscolherDocumento && (
          <section className="cc-documento" aria-labelledby="cc-documento-t">
            <h2 id="cc-documento-t" className="cp-lab">Tipo do documento</h2>
            {r.assinatura ? (
              <p className="cp-nota" data-testid="campo-documento">Orçamento: o pedido já tem a assinatura do cliente.</p>
            ) : (
              <div className="cc-prazos" role="radiogroup" aria-labelledby="cc-documento-t" {...radiosTeclado()}>
                {DOCUMENTOS.map((d) => (
                  <button type="button" role="radio" aria-checked={documento === d.valor} key={d.valor} className="cp-chip" onClick={() => c.definirDocumento(d.valor === "venda" ? "venda" : undefined)} data-testid={`campo-documento-${d.valor}`}>{d.nome}</button>
                ))}
              </div>
            )}
          </section>
        )}

        <ul className="cc-linhas-revisao" aria-label="Cliente e pagamento">
          <li>
            <span><small>Cliente</small><b>{cliente!.nome}</b></span>
            <Link to="/campo/pedido" search={{ passo: "cliente" } as never} className="btn" aria-label="Alterar o cliente">Alterar</Link>
          </li>
          <li>
            <span><small>Pagamento</small><b>{textoDaCondicao(pag)}</b><small>{vencimentosTexto(pag, c.totalFinal)}</small></span>
            <Link to="/campo/pedido" className="btn" aria-label="Alterar o pagamento">Alterar</Link>
          </li>
        </ul>

        <CreditoDoVendedor creditos={regras.creditos} clienteId={cliente!.id} />
        {regras.limites.length > 0 && (
          <details className="cp-lim" data-testid="campo-limites">
            <summary>Seus limites ({regras.limites.length})</summary>
            <ul>{regras.limites.map((l) => <li key={l.chave}><b>{l.nome}:</b> {l.texto}</li>)}</ul>
          </details>
        )}
        {pedidosHojeFalharam(pedidosHoje) && <ErroOpcoes q={pedidosHoje} oque="os pedidos de hoje deste cliente" />}
        {/* sem a ficha, o ponto de crédito (limite e situação do cliente) não aparece e o pedido parece liberado */}
        <ErroOpcoes q={ficha} oque="o limite de crédito do cliente" />
        {assinado && (
          <p className="cp-ok-msg" data-testid="campo-assinado"><PenNib className="ic" />Assinado pelo cliente{r.assinatura!.lat != null ? " · localização registrada" : " · sem localização"}. Corrigir o pedido exige nova assinatura.</p>
        )}
        {assinaturaAlterada(r) && (
          <section className="cp-pts" aria-label="Assinatura" data-testid="campo-assinatura-alterada">
            <h2><Warning className="ic" />Documento alterado, assinar novamente</h2>
            <ul><li>O pedido foi alterado após a assinatura do cliente. Se enviar assim, o orçamento é enviado sem assinatura.</li></ul>
          </section>
        )}

        <h2 className="cp-lab">Itens do pedido<Link to="/campo" className="cp-lab-r" data-testid="campo-mais-produtos"><Plus className="ic" />Adicionar produtos</Link></h2>
        <LinhasDoPedido />
        <Economia valor={c.economia} />
        <Margem linhas={c.linhas} totalFinal={c.totalFinal - c.freteValor} />
        <button type="button" className="cp-mais-op" aria-haspopup="dialog" onClick={() => setOpcoes(true)} data-testid="campo-mais-opcoes">
          <span>Mais opções: desconto, frete, cupom e observações</span>
        </button>
        {(c.desconto || c.observacoes) && (
          <p className="cp-nota" data-testid="campo-revisar-desconto">
            {c.desconto ? `Desconto no pedido: ${c.desconto}${c.descontoTipo === "percentual" ? "%" : " (R$)"}. ` : ""}{c.observacoes}
          </p>
        )}
        {(c.freteValor > 0 || c.cupom || c.observacoesInternas) && (
          <ul className="cc-extras" aria-label="Frete, cupom e observação interna" data-testid="campo-revisar-extras">
            {c.freteValor > 0 && <li>Frete: {brl(c.freteValor)}</li>}
            {c.cupom && <li>Cupom {c.cupom}: {c.cupomCalculo?.erro ?? (c.cupomDesconto > 0 ? `− ${brl(c.cupomDesconto)}` : "desconto ainda não calculado")}</li>}
            {c.observacoesInternas && <li>Observação interna: {c.observacoesInternas}</li>}
          </ul>
        )}
        {!online && (
          <p className="cp-nota" role="status" data-testid="campo-enviar-offline"><CloudSlash className="ic" /> Sem conexão: «{venda ? "Registrar venda" : "Enviar pedido"}» coloca o pedido na fila, para envio após a reconexão.</p>
        )}
      </div>

      <Folha aberta={opcoes} titulo="Mais opções do pedido" onFechar={() => setOpcoes(false)}>
        <div className="cp-pedido cp-mais-box">
          <CamposDoPedido />
          <CamposDoCelular />
          <button type="button" className="cp-link" onClick={formularioCompleto} data-testid="campo-formulario-completo">Ver formulário completo</button>
        </div>
      </Folha>
      <FolhaDeAcoes
        aberta={acoes}
        onFechar={() => setAcoes(false)}
        acoes={[
          // a assinatura do cliente na tela é do orçamento
          ...(venda ? [] : [{ rotulo: assinaturaValida(r) ? "Assinar novamente" : "Assinar e salvar", icone: PenNib, aoTocar: () => setAssinando(true) }]),
          // a folha fecha voltando no histórico, o que é assíncrono: sem esperar, esse «voltar» chegava depois de a tela já ter
          // ido para a lista e a desfazia
          { rotulo: "Salvar rascunho", aoTocar: () => void historicoAssentado().then(() => salvar()) },
        ]}
      />
      <AssinaturaSheet aberto={assinando} onFechar={() => setAssinando(false)} cliente={cliente!.nome} total={c.totalFinal} hash={hashDocumento(r)} fotoAnterior={r.assinatura?.foto} onConfirmar={assinar} />
    </Tela>
  );
}
