// `/campo/pedido` no celular (CEL-05): cliente e condições de pagamento em duas etapas (`Passos`). Nenhuma avança sem o que
// precisa e o botão diz o que falta. O carrinho do topo abre os itens em qualquer etapa.
import { ShoppingCart, Warning } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useRef, useState } from "react";
import { brl } from "../../../lib/format";
import { textoArmazemIndisponivel } from "../../../lib/offline/armazem-erro";
import { useSemArmazem } from "../../../lib/offline/use-sem-armazem";
import { useMe } from "../../../lib/session";
import { useRede } from "../../../lib/offline/rede";
import { levarAoCampo } from "../../../ui/celular/falta";
import { Passos } from "../../../ui/celular/Passos";
import { useCarrinho } from "../carrinho";
import { faixaNaoGuardadoVisivel } from "../carrinho-gravacao";
import { usePedidosHoje } from "../cliente";
import { AvisoRepeticao, ComecoPedido } from "../ComecoPedido";
import { FichaDoCliente } from "../EscolherCliente";
import { faltaNoPlano } from "../pagamento-regras";
import { registrarUsoForma } from "../passos";
import { AvisoParado } from "./AvisoParado";
import { ClienteDoPedido } from "./ClienteDoPedido";
import { abrirItens } from "./itens";
import { PagamentoCelular, textoDaCondicao, usePrazoIndevido } from "./PagamentoCelular";
import { contagemDeItens } from "./proximo";
import "../pedido.css";
import "../cliente-campo.css";
import "./pedido-celular.css";

export default function PedidoCelular() {
  const c = useCarrinho();
  if (!c.carregado) return <div className="cp-pg" />;
  return <Etapas />;
}

function Etapas() {
  const c = useCarrinho();
  const { data: me } = useMe();
  const nav = useNavigate();
  const semArmazem = useSemArmazem();
  const [atual, setAtual] = useState(() => (c.cliente && new URLSearchParams(window.location.search).get("passo") !== "cliente" ? 1 : 0));
  // «?passo=cliente» sai do endereço quando a etapa avança: recarregar, ou entrar de novo, volta à etapa em que se está.
  // A etapa só muda depois de o endereço gravado, porque ela empilha a própria entrada no histórico («voltar» do aparelho).
  const mudarEtapa = (n: number) => {
    if (n > 0 && new URLSearchParams(window.location.search).has("passo")) void nav({ to: "/campo/pedido", search: {} as never, replace: true }).then(() => setAtual(n));
    else setAtual(n);
  };
  const area = useRef<HTMLDivElement>(null);
  const pag = c.pagamento?.confirmado ? c.pagamento : undefined;
  const planoFalta = pag?.quando === "plano" && pag.plano ? faltaNoPlano(pag.plano, c.totalFinal) : null;
  const temLinhas = c.linhas.length > 0;
  const indevido = usePrazoIndevido();
  // erro-silencioso: só o selo «N pedidos hoje» da ficha; a falha é avisada na etapa do cliente
  const pedidosHoje = usePedidosHoje(useRede().online);

  const naoGuardado = faixaNaoGuardadoVisivel(c.naoGuardado, semArmazem) && (
    <div className="cp-strip w" role="status" data-testid="campo-pedido-nao-guardado">
      <Warning className="ic" />
      <span>{textoArmazemIndisponivel("o pedido")}</span>
    </div>
  );
  const parado = c.parado && <AvisoParado aoContinuar={c.retomar} aoDescartar={c.descartar} />;
  const ir = (seletor: string) => () => levarAoCampo(area.current?.querySelector<HTMLElement>(seletor) ?? null);
  const faltaCliente = c.cliente ? null : { texto: "Selecione o cliente", ir: ir(".cc-busca input") };
  const faltaPagamento = !temLinhas
    ? { texto: "Adicione produtos", ir: () => void nav({ to: "/campo" }) }
    : !pag
      ? { texto: "Selecione o pagamento", ir: ir(".cc-forma") }
      : indevido
        ? { texto: "Ajuste o pagamento", ir: ir('[data-testid="campo-pag-a-vista"]') }
        : planoFalta
        ? { texto: "Revise as parcelas", ir: ir('[data-testid="campo-pag-alterar"]') }
        : null;

  return (
    <div ref={area} className="cc-fluxo" data-testid="campo-pedido">
      <Passos
        nome="campo-pedido"
        titulo={atual === 0 ? "Cliente do pedido" : "Condições de pagamento"}
        acoes={[{ rotulo: "Itens do pedido", icone: ShoppingCart, selo: c.itens, aoTocar: abrirItens }]}
        atual={atual}
        aoMudar={mudarEtapa}
        aoVoltar={() => void nav({ to: "/campo" })}
        aoConcluir={() => {
          if (me && pag) registrarUsoForma(`${me.user_id}:${me.loja_atual.id}`, pag.forma_id);
          void nav({ to: "/campo/revisar" });
        }}
        rotuloConcluir="Revisar pedido"
        resumo={c.itens ? { rotulo: atual === 1 && pag ? textoDaCondicao(pag) : contagemDeItens(c.itens), valor: brl(c.totalFinal) } : undefined}
        passos={[
          {
            id: "cliente",
            titulo: "Cliente",
            falta: faltaCliente,
            conteudo: (
              <>
                {naoGuardado}
                {parado}
                <ClienteDoPedido
                  selecionadoId={c.cliente?.id}
                  onEscolher={(cliente) => {
                    c.definirCliente(cliente);
                    mudarEtapa(1);
                  }}
                />
              </>
            ),
          },
          {
            id: "pagamento",
            titulo: "Pagamento",
            falta: faltaPagamento,
            conteudo: (
              <div className="campo-cli cc-pagamento">
                {naoGuardado}
                {parado}
                {c.cliente && (
                  <>
                    <FichaDoCliente cliente={c.cliente} hoje={pedidosHoje.data?.[c.cliente.id]?.n} />
                    {/* «Repetir» cai nesta etapa: o que ficou de fora e o que mudou de preço precisa aparecer aqui, não só no carrinho */}
                    {c.rascunho?.repeticao && <AvisoRepeticao r={c.rascunho.repeticao} onEntendi={() => c.definirRepeticao(undefined)} />}
                  </>
                )}
                {temLinhas ? <PagamentoCelular /> : c.cliente && <ComecoPedido cliente={c.cliente} />}
              </div>
            ),
          },
        ]}
      />
    </div>
  );
}
