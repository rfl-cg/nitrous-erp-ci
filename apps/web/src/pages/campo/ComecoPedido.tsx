import { ArrowCounterClockwise, CaretRight, Check, Info, Package, Sparkle, Tag, Warning, WifiSlash } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import { dataCurta } from "../../lib/datas";
import { brl } from "../../lib/format";
import { lerGuardado } from "../../lib/offline/leituras";
import { ehErroDeRede } from "../../lib/offline/rede";
import { escopoDe } from "../../lib/offline/armazem";
import { useCan, useMe } from "../../lib/session";
import type { ClienteCampo } from "./cliente";
import { useCliente360 } from "./Cliente360";
import { useLevarAoPedido } from "./repetir";
import type { NotaRepeticao, Repeticao, TipoNota } from "./repetir-regras";
import type { RotaCampo } from "./rota-local";
import "./repetir.css";

function Opcao({ icone, titulo, texto, forte, children }: { icone: ReactNode; titulo: string; texto: string; forte?: boolean; children: (classe: string, miolo: ReactNode) => ReactNode }) {
  return children(`cp-op ${forte ? "forte" : ""}`, (
    <>
      <span className="cp-op-ic" aria-hidden>{icone}</span>
      <span className="cp-op-t">
        <b>{titulo}</b>
        <small>{texto}</small>
      </span>
      <CaretRight className="ic cp-op-go" aria-hidden />
    </>
  ));
}

/** «Repetir o último pedido»: só para quem já comprou. Sem sinal vale o que veio com a rota; sem isso, diz por quê. */
function RepetirUltimo({ cliente }: { cliente: ClienteCampo }) {
  const me = useMe().data;
  const { repetir, ocupado } = useLevarAoPedido();
  // a rota baixada de manhã traz a ficha das paradas; lê do aparelho, sem pedir a rota de novo
  // erro-silencioso: ler o aparelho não falha (sem armazém vem vazio), e sem a rota guardada a ficha vem do servidor
  const rota = useQuery({
    queryKey: ["campo", "rota-guardada", me?.user_id, me?.loja_atual.id],
    enabled: !!me,
    networkMode: "always",
    queryFn: async () => (await lerGuardado<RotaCampo>(escopoDe(me!), "rota-campo")) ?? null,
  });
  const q = useCliente360(cliente.id, rota.data?.clientes_360);
  const ficha = q.data ?? rota.data?.clientes_360.find((f) => f.cliente_id === cliente.id);

  if (!ficha) {
    if (q.fetchStatus === "paused" || (q.isError && ehErroDeRede(q.error))) {
      return (
        <div className="cp-op sem" role="status" data-testid="campo-repetir-sem-sinal">
          <span className="cp-op-ic" aria-hidden><WifiSlash className="ic" /></span>
          <span className="cp-op-t">
            <b>Repetir o último pedido</b>
            <small>Sem sinal, e as compras deste cliente não vieram com a rota. Escolha no catálogo.</small>
          </span>
        </div>
      );
    }
    return q.isPending ? <div className="cp-op carregando" aria-hidden data-testid="campo-repetir-carregando" /> : null;
  }
  const compra = ficha.ultimas_compras.find((p) => p.linhas?.length);
  if (!compra) return null;
  return (
    <Opcao forte icone={<ArrowCounterClockwise className="ic" />} titulo="Repetir o último pedido" texto={`${dataCurta(compra.data)} · ${compra.itens} ${compra.itens === 1 ? "item" : "itens"} · ${brl(compra.total)}`}>
      {(classe, miolo) => (
        <button type="button" className={classe} disabled={ocupado} onClick={() => void repetir({ id: cliente.id, nome: cliente.nome }, compra)} data-testid="campo-repetir-ultimo">{miolo}</button>
      )}
    </Opcao>
  );
}

/** O pedido vazio com o cliente já escolhido: três caminhos grandes em vez de um link fino. */
export function ComecoPedido({ cliente, painel }: { cliente: ClienteCampo; painel?: boolean }) {
  const can = useCan();
  const rotas = can("rotas.visitar") || can("rotas.ver");
  const repete = rotas && !cliente.provisorio && can("vendas.orcamentos.criar");
  return (
    <section className="cp-comeco" aria-label="Comece por aqui" data-testid="campo-comeco">
      <h2 className="cp-lab">Comece por aqui</h2>
      {repete && <RepetirUltimo cliente={cliente} />}
      {rotas && (
        <Opcao icone={<Sparkle className="ic" />} titulo="Ver a sugestão" texto="O que costuma levar e o que faltou">
          {(classe, miolo) => <Link to="/campo/sugestao" className={classe} data-testid="campo-sugestao-link">{miolo}</Link>}
        </Opcao>
      )}
      {painel ? (
        <p className="cp-nota">Ou toque em + nos produtos ao lado.</p>
      ) : (
        <Opcao icone={<Package className="ic" />} titulo="Escolher no catálogo" texto="Buscar, bipar ou abrir por grupo">
          {(classe, miolo) => <Link to="/campo" className={classe} data-testid="campo-comeco-catalogo">{miolo}</Link>}
        </Opcao>
      )}
    </section>
  );
}

const ICONE: Record<TipoNota, typeof Info> = { fora: Warning, preco: Tag, estoque: Package, atencao: Info };
const ORDEM: TipoNota[] = ["fora", "preco", "estoque", "atencao"];
/** Quantas notas além das de fora aparecem antes de «Ver todas». */
const VISIVEIS = 5;

/** Depois de repetir: o que entrou e o que mudou desde aquela compra. O que ficou de fora aparece sempre, por inteiro. */
export function AvisoRepeticao({ r, onEntendi }: { r: Repeticao; onEntendi: () => void }) {
  const [tudo, setTudo] = useState(false);
  const fora = r.notas.filter((n) => n.tipo === "fora");
  const outras = r.notas.filter((n) => n.tipo !== "fora").sort((a, b) => ORDEM.indexOf(a.tipo) - ORDEM.indexOf(b.tipo));
  const linha = (n: NotaRepeticao) => {
    const Icone = ICONE[n.tipo];
    return (
      <li key={`${n.tipo}-${n.nome}-${n.texto}`} className={n.tipo} data-testid={`repeticao-${n.tipo}`}>
        <Icone className="ic" aria-hidden />
        <span>{n.nome && <b>{n.nome}: </b>}{n.tipo === "fora" ? `não entrou, ${n.texto}` : n.texto}</span>
      </li>
    );
  };
  const escondidas = tudo ? 0 : Math.max(0, outras.length - VISIVEIS);
  return (
    <section className="cp-rep" aria-labelledby="cp-rep-t" data-testid="campo-repeticao">
      <h2 id="cp-rep-t">{r.incluidos > 0 ? `Pedido de ${dataCurta(r.data)} repetido` : `Nada do pedido de ${dataCurta(r.data)} pode ser vendido hoje`}</h2>
      <p>
        {r.incluidos > 0 && <><Check className="ic" aria-hidden />{r.incluidos} {r.incluidos === 1 ? "item entrou" : "itens entraram"} com o preço de hoje.</>}
        {fora.length > 0 && ` ${fora.length} ${fora.length === 1 ? "ficou de fora" : "ficaram de fora"}.`}
        {r.somou && " Somei ao que já estava no pedido."}
        {r.guardado_de && ` O pedido de ${r.guardado_de} ficou guardado em Rascunhos.`}
      </p>
      {r.notas.length > 0 && <ul>{fora.map(linha)}{outras.slice(0, outras.length - escondidas).map(linha)}</ul>}
      <div className="cp-rep-ac">
        {escondidas > 0 && <button type="button" className="btn" onClick={() => setTudo(true)} data-testid="repeticao-ver-todas">Ver mais {escondidas}</button>}
        <button type="button" className="btn" onClick={onEntendi} data-testid="repeticao-entendi">Entendi</button>
      </div>
    </section>
  );
}
