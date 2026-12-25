import { useRef } from "react";
import { BLOCO_ENDERECO, preencher, preencherCEP } from "./auto-consulta";
import { useCepAuto } from "./consulta-cep";
import { comCodigoDaCidade } from "./consulta-cep-mapa";
import { useCnpjAuto } from "./consulta-cnpj";
import { digits } from "./format";
import { caberNoCadastro, normalizarReceita } from "./consulta-cnpj-mapa";

/** Uma «parte» de documento fiscal: destinatário, tomador, local de retirada ou de entrega. */
export type Parte = { documento?: string; nome?: string; cep?: string; logradouro?: string; numero?: string; complemento?: string; bairro?: string; cidade?: string; uf?: string; codigo_municipio?: string; telefone?: string; email?: string };

/**
 * CNPJ e CEP que se consultam sozinhos nos dados de uma parte (CNPJ-62): só preenche o que está vazio, ou o que a consulta (ou o cadastro
 * escolhido) tinha posto e ninguém mexeu. `aplicar` recebe só o que muda.
 */
export function useParteAuto<T extends Parte>(
  valor: T,
  aplicar: (mudancas: Partial<T>) => void,
  o: { nome?: number; email?: number; semCodigoMunicipio?: boolean; aoFalharCEP?: (erro: unknown) => void } = {},
) {
  const v = useRef(valor);
  v.current = valor;
  const anterior = useRef<Record<string, unknown>>({});
  const gravar = (p: ReturnType<typeof preencher>, ibge?: string) => {
    anterior.current = p.anterior;
    if (!Object.keys(p.mudancas).length) return;
    const m = p.mudancas as Parte;
    const atual = { cidade: v.current.cidade ?? "", uf: v.current.uf ?? "", codigo_municipio: v.current.codigo_municipio ?? "" };
    aplicar((ibge === undefined ? m : comCodigoDaCidade(atual, m, ibge)) as Partial<T>);
  };
  const cnpj = useCnpjAuto({
    aoAchar: (receita) => {
      const r = normalizarReceita(receita);
      const { codigo_ibge, ...endereco } = r.endereco;
      const d = caberNoCadastro({ ...endereco, razao_social: r.razao_social, email: r.email, telefone: r.telefone });
      const { razao_social, email, ...resto } = d;
      const novo = { ...resto, nome: razao_social?.slice(0, o.nome), email: email?.slice(0, o.email), codigo_municipio: codigo_ibge };
      gravar(preencher(v.current as Record<string, unknown>, novo, anterior.current, [BLOCO_ENDERECO]));
    },
  });
  const cep = useCepAuto({
    aoAchar: (r, lido) => {
      if (digits(v.current.cep) !== lido) return;
      gravar(preencherCEP(v.current as Record<string, unknown>, r, anterior.current), o.semCodigoMunicipio ? undefined : r.codigo_ibge);
    },
    aoFalhar: (erro) => o.aoFalharCEP?.(erro),
  });
  return {
    estado: cnpj.estado(valor.documento ?? ""),
    digitarDocumento: (texto: string) => cnpj.digitou(texto),
    digitarCEP: (texto: string) => cep.digitou(texto),
    buscarDeNovo: () => void cnpj.consultar(v.current.documento ?? ""),
    /** Outro cadastro nos campos (escolhido na busca, ou nenhum): o que veio dele pode ser trocado por outro CNPJ. */
    reiniciar: (doCadastro: Parte = {}) => {
      const { documento: _d, ...campos } = doCadastro;
      anterior.current = campos;
      cnpj.esquecer();
      cep.esquecer();
    },
  };
}
