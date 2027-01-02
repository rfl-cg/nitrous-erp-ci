import { Tag } from "@phosphor-icons/react";
import type { Schemas } from "@nitrous/api-client";
import { hojeISO } from "../../lib/datas";
import { brl } from "../../lib/format";
import type { RegrasPromo } from "./carrinho-calculo";
import { promocaoDoProduto } from "./promocoes-calculo";
import "./promo.css";

/** campo-54: de onde veio o preço da linha («Promoção Semana do Arroz · 20%»). */
export const SeloPromo = ({ origem }: { origem?: string }) =>
  origem ? (
    <span className="cp-promo" data-testid="campo-promo">
      <Tag className="ic" aria-hidden />
      {origem}
    </span>
  ) : null;

/** O preço «de», riscado, na frente do «por». */
export const Cheio = ({ de }: { de: number }) => (
  <s className="cp-de num" data-testid="campo-preco-de">
    <span className="sr-only">de </span>
    {brl(de)}
  </s>
);

/**
 * O preço de uma unidade no cartão do produto: «de/por» quando a promoção já vale com 1 un, e o nome dela quando pede condição
 * (leve 3 pague 2, combo, mínimo). `preco` é o da tabela mostrada. Sem promoção, sai só o preço, como antes.
 */
export function PrecoProduto({ item, preco, unidade, promos, className }: { item: Pick<Schemas["CampoItem"], "id" | "grupo_id" | "unidade"> & { variacao_id?: string }; preco: string | undefined; unidade?: string; promos: RegrasPromo | undefined; className: string }) {
  const p = preco !== undefined && promos?.promocoes?.length ? promocaoDoProduto({ item_id: item.variacao_id ?? item.id, pai_id: item.id, grupo_id: item.grupo_id }, Number(preco), promos.promocoes, hojeISO()) : null;
  return (
    <>
      <span className={className}>
        {p?.por !== undefined && <Cheio de={Number(preco)} />}
        {brl(p?.por ?? preco)}
        {unidade && <small> /{unidade}</small>}
      </span>
      <SeloPromo origem={p?.texto} />
    </>
  );
}

/** Na folha do produto: a promoção que ainda pede condição para a quantidade escolhida. */
export function PrecoCondicional({ item, preco, promos }: { item: Pick<Schemas["CampoItem"], "id" | "grupo_id">; preco: string; promos: RegrasPromo }) {
  const p = promocaoDoProduto({ item_id: item.id, pai_id: item.id, grupo_id: item.grupo_id }, Number(preco), promos.promocoes ?? [], hojeISO());
  return <SeloPromo origem={p?.texto} />;
}

export const Economia = ({ valor }: { valor: number }) =>
  valor > 0.004 ? (
    <p className="cp-promo cp-economia" data-testid="campo-economia">
      <Tag className="ic" aria-hidden />
      Promoção: <b className="num">{brl(valor)}</b> a menos neste pedido
    </p>
  ) : null;
