import { MagnifyingGlass } from "@phosphor-icons/react";
import type { ReactNode } from "react";
import { digits, formatarNCM } from "../lib/format";
import { api } from "../lib/session";
import { BuscaCampo } from "./BuscaCampo";

/*
 * Busca nas tabelas oficiais de CFOP e de CEST (nota-55). O campo continua como sempre (quem sabe o código só digita); o botão ao
 * lado abre a busca por código ou por descrição, e a escolha preenche o campo. As tabelas ficam no servidor (`/consultas/cfop` e
 * `/consultas/cest`): nada entra no bundle inicial.
 */

/** O campo com o botão da busca ao lado. */
function ComBusca({ children, busca }: { children: ReactNode; busca: ReactNode }) {
  return (
    <div className="inbtn">
      {children}
      {busca}
    </div>
  );
}

const lupa = <MagnifyingGlass className="ic" />;

/**
 * `titulo` nomeia o botão e a folha (não repita o rótulo do campo, para os dois não se confundirem). Fora do transporte, a lista
 * traz só os CFOP que a tabela oficial libera para NF-e (o campo continua aceitando o que for digitado).
 */
export function CampoCFOP({ children, titulo, direcao, transporte, onEscolher }: { children: ReactNode; titulo: string; direcao?: "entrada" | "saida"; transporte?: boolean; onEscolher: (codigo: string) => void }) {
  return (
    <ComBusca
      busca={
        <BuscaCampo
          botao={lupa}
          label={titulo}
          placeholder="Código ou descrição"
          min={2}
          buscar={(q) => api.call(api.client.GET("/consultas/cfop", { params: { query: { q, direcao, transporte, nfe: transporte ? undefined : true, limite: 30 } } }))}
          render={(c) => (
            <>
              <span className="mono">{c.codigo}</span>
              <small>{c.descricao}</small>
            </>
          )}
          onPick={(c) => onEscolher(c.codigo)}
        />
      }
    >
      {children}
    </ComBusca>
  );
}

/** O convênio liga o CEST a outros NCMs (as linhas sem NCM são as genéricas do segmento e não levam marca). */
const foraDoNCM = (prefixos: string[], ncm: string) => prefixos.length > 0 && !prefixos.some((p) => ncm.startsWith(p));

/** Com o NCM preenchido, a busca já abre com os CESTs que o convênio liga a ele; um termo acha também os de fora, marcados. */
export function CampoCEST({ children, ncm, onEscolher }: { children: ReactNode; ncm?: string; onEscolher: (codigo: string) => void }) {
  const digitos = digits(ncm ?? "");
  const doNCM = digitos.length === 8 ? digitos : undefined;
  return (
    <ComBusca
      busca={
        <BuscaCampo
          botao={lupa}
          label="Buscar CEST na tabela oficial"
          placeholder={doNCM ? `Sugestões para o NCM ${doNCM}; ou código ou descrição` : "Código ou descrição"}
          min={doNCM ? 0 : 2}
          buscar={(q) => api.call(api.client.GET("/consultas/cest", { params: { query: { ncm: doNCM, q: q || undefined, limite: 30 } } }))}
          render={(c) => (
            <>
              <span className="mono">{c.codigo}</span>
              <small>{c.descricao}</small>
              {doNCM && foraDoNCM(c.ncms, doNCM) && <span className="status s-draft">Fora do NCM</span>}
            </>
          )}
          onPick={(c) => onEscolher(c.codigo)}
        />
      }
    >
      {children}
    </ComBusca>
  );
}

/** A consulta e a linha do NCM, as mesmas no cadastro do produto e nas outras buscas de NCM. */
export const buscaNCM = {
  min: 2,
  placeholder: "Ex.: 2202 ou refrigerante",
  buscar: (q: string) => api.call(api.client.GET("/consultas/ncm", { params: { query: { q } } })),
  render: (n: { codigo: string; descricao: string }) => (
    <>
      <span className="mono">{formatarNCM(n.codigo)}</span>
      <small>{n.descricao}</small>
    </>
  ),
};

/** NCM por código ou descrição, ao lado de um campo que já existe. */
export function CampoNCM({ children, onEscolher }: { children: ReactNode; onEscolher: (codigo: string) => void }) {
  return (
    <ComBusca
      busca={
        <BuscaCampo
          botao={lupa}
          label="Buscar na tabela de classificação fiscal"
          {...buscaNCM}
          onPick={(n) => onEscolher(n.codigo)}
        />
      }
    >
      {children}
    </ComBusca>
  );
}
