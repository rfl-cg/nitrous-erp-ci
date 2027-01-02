import { ehProblema } from "@nitrous/api-client";
import { ehStatus } from "../../lib/erro";
import { CloudSlash, ListChecks, PaperPlaneTilt, PencilSimple, PenNib, Warning } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useRef, useState } from "react";
import { useModoUI } from "../../shell/modo-ui";
import { brl, iniciais } from "../../lib/format";
import { escopoDe } from "../../lib/offline/armazem";
import { api, useCan, useMe } from "../../lib/session";
import { Empty, useToast } from "../../ui/ui";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { sub } from "../vendas/blocos";
import { hoje } from "../vendas/comum";
import { assinaturaAlterada, assinaturaValida, hashDocumento } from "./assinatura";
import { AssinaturaSheet } from "./AssinaturaSheet";
import { subCampo, useCarrinho, type AssinaturaCampo, type RascunhoCampo } from "./carrinho";
import { creditoDoCadastro } from "./credito";
import { CreditoDoVendedor } from "./Credito";
import { Cheio, Economia, SeloPromo } from "./Promo";
import { docDe, pedidosHojeFalharam, usePedidosHoje } from "./cliente";
import { Margem } from "./Margem";
import { Rodape } from "./Pedido";
import { comUnidade, juntar, LinhaProduto } from "../../ui/LinhaProduto";
import { fraseResumo, montarPedidoInput, pagamentoResumo, pendencia, pontosParaConferir, prazoTexto, type Ponto } from "./passos";
import { aplicarResultado, enviarPedido, guardar, pedirAba, pedirFecho, pontosDe, useOnline, type Resultado } from "./guardados";
import { confirmado } from "./guardados-regras";
import { documentoDoPedido, nomeDoDocumento, numeroDoDocumento, PERM_ORCAR, PERM_VENDER_DIRETO } from "./documento";
import { enfileirarPedido } from "./fila-campo";
import { envioSuspenso } from "../../lib/offline/envio";
import { useAvisarFalha } from "../../ui/useAvisarFalha";
import { useRegrasCampo } from "./regras";
import { parseNum, virgula } from "../../lib/numeros";
import "./pedido.css";

const RevisarCelular = lazy(() => import("./celular/RevisarCelular"));

type Conferencia = { ok: true; total?: string; creditoUsado?: string; aviso?: string; flex?: { consumo: string; saldo_apos: string } } | { ok: false; campos: Record<string, string>; mensagem: string; gerente: boolean };

type Enviado = Extract<Resultado, { tipo: "ok" }>;

/** Para onde a revisão leva depois do envio. `limpar` esvazia o pedido em andamento: quem mostra a própria tela guarda antes o que vai mostrar. */
export type DestinoDoEnvio = {
  enviado: (base: RascunhoCampo, res: Enviado, limpar: () => void) => void;
  naFila: (base: RascunhoCampo, limpar: () => void) => void;
  /** O servidor recusou o envio e os pontos foram atualizados: quem tem a tela menor avisa e leva até eles. */
  recusado?: () => void;
};

/** A revisão do pedido, a mesma no computador e no celular: pontos para conferir, código do gerente, rascunho, assinatura e envio. */
export function useRevisaoDoPedido(destino: DestinoDoEnvio) {
  const c = useCarrinho();
  const nav = useNavigate();
  const regras = useRegrasCampo();
  const [codigo, setCodigo] = useState("");
  const [aplicado, setAplicado] = useState("");
  const { data: me } = useMe();
  const online = useOnline();
  const toast = useToast();
  const avisar = useAvisarFalha();
  const qc = useQueryClient();
  const [enviando, setEnviando] = useState(false);
  const [assinando, setAssinando] = useState(false);
  const trava = useRef(false); // duas pancadas no botão no mesmo instante: só a primeira envia
  // o que o sistema recusou no envio: vira ponto para conferir, igual ao da conferência
  const [recusa, setRecusa] = useState<string[]>([]);
  const [jaVisto, setJaVisto] = useState<number>(); // campo-54: total do sistema que um envio desta tela já mostrou
  const r = c.rascunho;
  const falta = pendencia(r);
  const pronto = !!r && falta.chave === "revisar";
  const cliente = c.cliente;
  const hojeISO = hoje();
  // CEL-05: orçamento ou venda, pela permissão; com as duas, a pessoa escolhe (o pedido assinado é orçamento)
  const can = useCan();
  const pode = { orcar: can(PERM_ORCAR), vender: can(PERM_VENDER_DIRETO) };
  const documento = documentoDoPedido(r?.documento, pode, !!r?.assinatura);
  const podeEscolherDocumento = pode.orcar && pode.vender;
  /** O pedido como vai ser guardado ou enviado: o documento fica nele, para o envio posterior e o sem sinal. */
  const comDocumento = (x: RascunhoCampo): RascunhoCampo => ({ ...x, documento: documento === "venda" ? "venda" : undefined });
  // erro-silencioso: quem avisa são as duas telas de revisão (ErroOpcoes), que recebem estas consultas
  const pedidosHoje = usePedidosHoje(pronto && online);
  // erro-silencioso: idem
  const ficha = useQuery({
    queryKey: ["clientes", "campo", "ficha", cliente?.id],
    enabled: pronto && online && !!cliente && !cliente.provisorio,
    retry: false,
    queryFn: () => api.call(api.client.GET("/clientes/{id}", { params: { path: { id: cliente!.id } } })),
  });
  // o servidor confere com as mesmas regras do envio e desfaz; erro de regra volta como 422 por campo
  const conferido = useQuery({
    queryKey: ["campo", "conferir", r?.id, r?.mexido_em, c.total, aplicado, documento],
    enabled: pronto && online && !c.parado,
    retry: false,
    gcTime: 0,
    queryFn: async (): Promise<Conferencia> => {
      try {
        const params = documento === "venda" ? { query: { etapa: "venda" as const } } : undefined;
        const res = await api.call(api.client.POST("/campo/conferir", { body: montarPedidoInput(r!, hojeISO, aplicado), params }));
        return { ok: true, total: res.total, creditoUsado: res.credito_usado ?? undefined, flex: res.flex ?? undefined, aviso: res.aviso ?? undefined };
      } catch (e) {
        if (ehStatus(e, 422)) return { ok: false, campos: e.fields, mensagem: e.message, gerente: ehProblema(e, "codigo-gerente-exigido") };
        throw e;
      }
    },
  });

  const f = ficha.data;
  const uso = f ? creditoDoCadastro(f) : null;
  const proprios = !pronto ? [] : pontosParaConferir(r!, {
    descontoMaxPct: regras.descontoMax,
    saldoFlex: regras.saldoFlex,
    pedidosHoje: pedidosHoje.data?.[cliente!.id],
    credito: f ? { limite: uso?.limite ?? undefined, emUso: uso?.em_uso, situacao: f.situacao } : null,
    total: c.totalFinal,
  });
  const servidor = conferido.data && !conferido.data.ok ? conferido.data : null;
  // parcelas acima do máximo do vendedor (REG-01): o código de gerente também autoriza, e o campo aparece
  const pedeCodigo = !!servidor && ("desconto" in servidor.campos || "codigo_gerente" in servidor.campos || ("parcelas" in servidor.campos && servidor.gerente));
  // a recusa de desconto do servidor já vale como ponto (o aviso do campo sobre o teto só repetiria); com o código do gerente aceito, o desconto está autorizado
  const autorizado = !!aplicado && conferido.data?.ok === true;
  // CRM-G11: o servidor aceitou o pedido gastando saldo flex: o desconto acima do teto não pede código, só avisa quanto sai do saldo
  const flexGasto = conferido.data?.ok === true && conferido.data.flex && Number(conferido.data.flex.consumo) > 0 ? conferido.data.flex : null;
  // PERM-16b: o servidor aceitou usando o crédito pré-autorizado: o desconto acima do teto não pede código
  const creditoUsado = conferido.data?.ok === true ? conferido.data.creditoUsado : undefined;
  const pontos: Ponto[] = [
    ...proprios.filter((p) => !((pedeCodigo || autorizado || flexGasto || creditoUsado) && p.chave === "desconto")),
    ...(creditoUsado ? [{ chave: "credito", forte: "Crédito liberado:", texto: `este pedido usa ${brl(creditoUsado)} do seu crédito pré-autorizado.` }] : []),
    ...(flexGasto ? [{ chave: "flex", forte: "Saldo flex:", texto: `o desconto acima do teto usa ${brl(flexGasto.consumo)} do seu saldo (restam ${brl(flexGasto.saldo_apos)}).` }] : []),
    ...(conferido.data?.ok && conferido.data.aviso ? [{ chave: "srv:aprovacao", texto: conferido.data.aviso }] : []),
    ...(servidor ? Object.entries(servidor.campos).map(([campo, msg]): Ponto => ({ chave: `srv:${campo}`, texto: msg })) : []),
    ...(servidor && !Object.keys(servidor.campos).length ? [{ chave: "srv", texto: servidor.mensagem }] : []),
    ...recusa.map((texto, i): Ponto => ({ chave: `env:${i}`, texto })),
    ...(conferido.isError ? [{ chave: "srv:rede", texto: "Não foi possível conferir com o sistema agora (sem conexão?). O pedido permanece salvo." }] : []),
  ];
  // campo-54: rede de segurança do preço «de/por»: o servidor calculou outro total do que a tela mostra
  const totalServidor = conferido.data?.ok ? Number(conferido.data.total) : null;
  if (totalServidor !== null && Math.abs(totalServidor - c.totalFinal) >= 0.005) pontos.push({ chave: "srv:total", forte: "Total no sistema:", texto: `${brl(totalServidor)}, a tela mostra ${brl(c.totalFinal)}.` });
  
  // ROB-90: «guardado neste aparelho» só depois de o aparelho guardar de verdade (`exigir`); se não guardou, o erro aparece e o pedido segue aberto
  const salvar = avisar(async () => {
    await guardar(comDocumento(r!), undefined, true);
    c.descartar();
    toast("Rascunho salvo neste aparelho");
    void nav({ to: "/campo/rascunhos" });
  }, "Não foi possível salvar o rascunho neste aparelho.");
  // «Assinar e salvar»: o traço fica no rascunho com o hash do documento de agora; o rascunho vira «Assinado» e não some sozinho
  const assinar = avisar(async (a: AssinaturaCampo) => {
    await guardar({ ...r!, assinatura: a }, undefined, true);
    setAssinando(false);
    c.descartar();
    pedirFecho({ assinado: r!.id, codigo: aplicado }); // VU-04: a lista abre com a folha «Pedido assinado», que já traz o envio
    void nav({ to: "/campo/rascunhos" });
  }, "Não foi possível salvar a assinatura neste aparelho.");
  // sem sinal (ou o envio não chegou): o pedido entra na fila e sobe sozinho quando o sinal voltar (VC-08)
  // ROB-90: se o aparelho não guardou o pedido, o erro aparece e o pedido NÃO sai do carrinho nem vira «Na fila»
  const naFila = avisar(async (base: RascunhoCampo) => {
    if (!me) return;
    await enfileirarPedido(escopoDe(me), base, { vendedorId: me.funcionario_id, codigoGerente: aplicado });
    destino.naFila(base, c.descartar);
  }, "Não foi possível colocar o pedido na fila.");
  const enviar = async () => {
    if (trava.current) return;
    trava.current = true;
    setEnviando(true);
    setRecusa([]);
    try {
      if (!online) return await naFila(comDocumento(r!));
      // `Idempotency-Key` = id do rascunho: repetir o toque, ou tentar de novo depois de uma falha de rede, nunca duplica o orçamento
      // campo-54: o total do sistema que o vendedor já viu nesta tela; enviar o confirma (menos quando o preço de tabela mudou)
      const base = { ...comDocumento(confirmado(r!)), data_envio: hojeISO, total_sistema: totalServidor ?? jaVisto };
      const res = await enviarPedido(base, { vendedorId: me?.funcionario_id, codigoGerente: aplicado });
      if (res.tipo === "ok") {
        await aplicarResultado(base, res);
        void qc.invalidateQueries({ queryKey: ["campo", "enviados"] });
        destino.enviado(base, res, c.descartar);
      } else if (res.tipo === "revisar" && res.mudancas) {
        // preço de tabela mudou: o pedido vai para «Para conferir», onde está «Usar os preços novos»
        await aplicarResultado(base, res);
        c.descartar();
        toast("O preço foi alterado no sistema: confira o pedido antes de enviar");
        void nav({ to: "/campo/rascunhos" });
      } else if (res.tipo === "revisar") {
        setJaVisto(res.total_sistema);
        setRecusa(pontosDe(res));
        destino.recusado?.();
        if (res.linhas) void qc.invalidateQueries({ queryKey: ["campo", "regras"] }); // campo-54: a tela passa a mostrar o total novo
      } else if (res.outraLoja) {
        toast(res.mensagem, "erro"); // TROCA-LOJA-63: não é falta de sinal: o pedido fica na tela, para a loja dele
      } else {
        await naFila(base);
      }
    } finally {
      trava.current = false;
      setEnviando(false);
    }
  };

  const aplicarCodigo = () => setAplicado(codigo.trim());
  return { c, r, pronto, falta, cliente, regras, online, pontos, pedeCodigo, codigo, setCodigo, aplicarCodigo, conferido, pedidosHoje, ficha, assinando, setAssinando, enviando, salvar, assinar, enviar, documento, podeEscolherDocumento };
}

/**
 * Revisar o pedido (passo 4): a venda lida em voz alta, os «pontos para conferir» e os itens. Os pontos vêm de duas fontes:
 * o que o campo já sabe (estoque do catálogo, preço abaixo da tabela, crédito, pedido hoje) e o que o servidor responde ao
 * conferir o pedido (mesmas regras do envio, sem gravar). «Salvar rascunho» e «Enviar ao sistema» são do VC-06; a assinatura do cliente na tela é do VC-07.
 */
export function CampoRevisar() {
  // CEL-05: no celular a revisão e a tela «Pedido enviado» são as do novo pedido
  return useModoUI() === "celular" ? <Suspense fallback={<div className="cp-pg" />}><RevisarCelular /></Suspense> : <RevisarAmplo />;
}

function RevisarAmplo() {
  const nav = useNavigate();
  const toast = useToast();
  const { c, r, pronto, falta, cliente, regras, online, pontos, pedeCodigo, codigo, setCodigo, aplicarCodigo, conferido, pedidosHoje, ficha, assinando, setAssinando, enviando, salvar, assinar, enviar, documento } = useRevisaoDoPedido({
    enviado: (base, res, limpar) => {
      limpar();
      const nome = nomeDoDocumento(res.pedido.etapa);
      toast(res.aviso ?? `${res.pedido.etapa === "venda" ? "Venda" : "Orçamento"} nº ${numeroDoDocumento(res.pedido) ?? ""} ${nome === "venda" ? "enviada" : "enviado"} ao sistema`, res.aviso ? "erro" : undefined);
      pedirAba("sistema");
      pedirFecho({ cartao: { id: base.id, aba: "sistema", focar: true } });
      void nav({ to: "/campo/rascunhos" });
    },
    naFila: (base, limpar) => {
      limpar();
      pedirFecho({ cartao: { id: base.id, aba: "rascunhos", focar: true } });
      toast(`Pedido na fila: será enviado ${envioSuspenso() ? "quando o acesso for restabelecido" : "após a reconexão"}`);
      void nav({ to: "/campo/rascunhos" });
    },
  });

  if (!c.carregado) return <div className="cp-pg" />;
  if (!pronto || !r) {
    return (
      <div className="cp-pg">
        <Empty title="O pedido ainda não está pronto" text={r ? `Pendente: ${falta.texto}.` : "Abra o catálogo e monte um pedido."} action={<Link className="btn primary" to={r ? "/campo/pedido" : "/campo"}>{r ? "Voltar ao pedido" : "Abrir o catálogo"}</Link>} />
      </div>
    );
  }
  const pag = r.pagamento!;
  const frase = fraseResumo(r, c.totalFinal);

  return (
    <div className="cp-pg cp-pedido cp-rev" data-testid="campo-revisar">
      <p className="cp-frase" data-testid="campo-frase">
        {frase.map((t, i) => (t.forte || t.destaque ? <b key={i} className={t.destaque ? "dst num" : undefined}>{t.t}</b> : <span key={i}>{t.t}</span>))}
      </p>

      {pontos.length > 0 ? (
        <section className="cp-pts" aria-label="Pontos para conferir" data-testid="campo-pontos">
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

      <CreditoDoVendedor creditos={regras.creditos} clienteId={cliente!.id} />

      {regras.limites.length > 0 && (
        <details className="cp-lim" data-testid="campo-limites">
          <summary>Seus limites ({regras.limites.length})</summary>
          <ul>
            {regras.limites.map((l) => (
              <li key={l.chave}>
                <b>{l.nome}:</b> {l.texto}
              </li>
            ))}
          </ul>
        </details>
      )}

      {pedidosHojeFalharam(pedidosHoje) && <ErroOpcoes q={pedidosHoje} oque="os pedidos de hoje deste cliente" />}
      {/* sem a ficha, o ponto de crédito (limite e situação do cliente) não aparece e o pedido parece liberado */}
      <ErroOpcoes q={ficha} oque="o limite de crédito do cliente" />
      {assinaturaValida(r) && r.assinatura && (
        <p className="cp-ok-msg" data-testid="campo-assinado"><PenNib className="ic" />Assinado pelo cliente{r.assinatura.lat != null ? " · localização registrada" : " · sem localização"}. Corrigir o pedido exige nova assinatura.</p>
      )}
      {assinaturaAlterada(r) && (
        <section className="cp-pts" aria-label="Assinatura" data-testid="campo-assinatura-alterada">
          <h2><Warning className="ic" />Documento alterado, assinar novamente</h2>
          <ul><li>O pedido foi alterado após a assinatura do cliente. Se enviar assim, o orçamento é enviado sem assinatura.</li></ul>
        </section>
      )}

      <h2 className="cp-lab">Cliente e pagamento</h2>
      <div className="cp-card2">
        <div className="cp-r1">
          <span className="cp-av" aria-hidden>{iniciais(cliente!.nome)}</span>
          <div className="cp-r1-t">
            <b>{cliente!.nome}</b>
            <small>{[docDe(cliente!), cliente!.cidade].filter(Boolean).join(" · ")}</small>
          </div>
          <Link to="/campo/pedido" className="btn" aria-label="Alterar o cliente">Alterar</Link>
        </div>
        <div className="cp-r2">
          <div><small>Pagamento</small><b>{pagamentoResumo(pag).split(" · ")[0]}</b></div>
          <div><small>Prazo</small><b>{prazoTexto(pag)}</b></div>
        </div>
      </div>

      <h2 className="cp-lab">Itens · {c.itens} {c.itens === 1 ? "produto" : "produtos"} · {virgula(String(c.unidades))} un<Link to="/campo/pedido" className="cp-lab-r"><PencilSimple className="ic" />Editar</Link></h2>
      <ul className="cp-card2 cp-itens lp-lista" aria-label="Itens do pedido">
        {r.linhas.map((l) => (
          <LinhaProduto
            key={l.item_id + l.variacao}
            foto={l.foto_id}
            nome={l.variacao ? `${l.nome} ${l.variacao}` : l.nome}
            secundaria={juntar(l.desconto_tipo === "percentual" && parseNum(l.desconto) ? `Desconto ${l.desconto}%` : "")}
            colunas={[
              { titulo: "Quantidade", valor: comUnidade(virgula(String(parseNum(l.quantidade) || 0)), l.unidade) },
              { titulo: "Preço", valor: brl(parseNum(l.valor_unit)) },
              { titulo: "Total", valor: <>{l.promo && <Cheio de={sub(l)} />}{brl(subCampo(l))}</> },
            ]}
            data-testid="campo-revisar-linha"
          >
            <SeloPromo origem={l.promo?.origem} />
          </LinhaProduto>
        ))}
      </ul>
      {(parseNum(c.desconto) || 0) > 0 && (
        <p className="cp-nota" data-testid="campo-revisar-desconto">Desconto no pedido: {c.desconto}{c.descontoTipo === "percentual" ? "%" : " (R$)"}</p>
      )}
      {c.observacoes && (
        <>
          <h2 className="cp-lab">Observação</h2>
          <p className="cp-card2 cp-obs">{c.observacoes}</p>
        </>
      )}

      <Rodape itens={c.itens} unidades={c.unidades} total={c.totalFinal}>
        <Economia valor={c.economia} />
        <Margem linhas={c.linhas} totalFinal={c.totalFinal - c.freteValor} />
        {!online && (
          <p className="cp-nota" role="status" data-testid="campo-enviar-offline"><CloudSlash className="ic" /> Sem conexão: «Enviar ao sistema» coloca o pedido na fila, para envio após a reconexão.</p>
        )}
        {documento === "venda" && <p className="cp-nota" data-testid="campo-documento">Este pedido será registrado como venda.</p>}
        <div className="cp-acoes2 cp-acoes3">
          <button type="button" className="btn primary" disabled={enviando} onClick={() => void enviar()} data-testid="campo-enviar">
            <PaperPlaneTilt className="ic" />{enviando ? "Enviando…" : "Enviar ao sistema"}
          </button>
          <button type="button" className="btn" onClick={() => void nav({ to: "/campo/pedido" })} data-testid="campo-corrigir">Corrigir</button>
          {documento !== "venda" && (
            <button type="button" className="btn cp-assinar" disabled={enviando} onClick={() => setAssinando(true)} data-testid="campo-assinar">
              <PenNib className="ic" />{assinaturaValida(r) ? "Assinar novamente" : "Assinar e salvar"}
            </button>
          )}
          <button type="button" className="btn" disabled={enviando} onClick={() => void salvar()} data-testid="campo-salvar">Salvar rascunho</button>
        </div>
      </Rodape>
      <AssinaturaSheet aberto={assinando} onFechar={() => setAssinando(false)} cliente={cliente!.nome} total={c.totalFinal} hash={hashDocumento(r)} fotoAnterior={r.assinatura?.foto} onConfirmar={assinar} />
    </div>
  );
}
