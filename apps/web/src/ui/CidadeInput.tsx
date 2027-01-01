import { useQuery } from "@tanstack/react-query";
import { useId } from "react";
import { useDebouncedValor } from "../lib/debounce";
import { api } from "../lib/session";
import { Input } from "./ui";

export type Municipio = { codigo: string; uf: string; nome: string };

/** Tira acento e caixa para comparar o texto digitado com o nome oficial do município. */
const norm = (s: string) => s.normalize("NFD").replace(/[̀-ͯ]/g, "").toLowerCase().replace(/[^a-z0-9]+/g, " ").trim();

/**
 * Campo de cidade com autocompletar da tabela de municípios do IBGE (IBGE-01).
 * Usa o `<datalist>` do navegador (funciona com o teclado e no toque) e só busca depois de digitar 2 letras ou quando a UF
 * já está escolhida; a lista vem do servidor (`/consultas/municipios`), então nada entra no bundle inicial.
 * `aoTexto` recebe o que a pessoa digita (o texto continua livre) e `aoEscolher` recebe o município quando o texto é igual
 * ao nome oficial de um da lista: o chamador grava a cidade, a UF e o código de uma vez.
 */
export function CidadeInput({ value, uf, aoTexto, aoEscolher, ...resto }: {
  value: string;
  uf?: string;
  aoTexto: (v: string) => void;
  aoEscolher?: (m: Municipio) => void;
  "aria-label"?: string;
  id?: string;
  className?: string;
}) {
  const lista = useId();
  const termo = useDebouncedValor(value, 200);
  const busca = termo.trim();
  // erro-silencioso: autocomplete: sem resposta o campo digitado vale como está
  const q = useQuery({
    queryKey: ["municipios", uf ?? "", busca],
    enabled: busca.length >= 2 || !!uf,
    staleTime: 10 * 60_000,
    queryFn: () => api.call(api.client.GET("/consultas/municipios", { params: { query: { uf: uf || undefined, q: busca || undefined, limite: 20 } } })) as Promise<Municipio[]>,
  });
  const opcoes = q.data ?? [];
  return (
    <>
      <Input
        {...resto}
        value={value}
        list={lista}
        autoComplete="off"
        onChange={(ev) => {
          const v = ev.target.value;
          aoTexto(v);
          const m = opcoes.filter((o) => norm(o.nome) === norm(v));
          if (m.length === 1) aoEscolher?.(m[0]);
        }}
      />
      <datalist id={lista}>
        {opcoes.map((m) => (
          <option key={m.codigo} value={m.nome} label={uf ? undefined : `${m.nome} / ${m.uf}`} />
        ))}
      </datalist>
    </>
  );
}
