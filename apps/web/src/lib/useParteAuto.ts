import { useRef } from "react";
import { BLOCO_ENDERECO } from "./auto-consulta";
import { useCepAuto } from "./consulta-cep";
import { comCodigoDaCidade } from "./consulta-cep-mapa";
import { useCnpjAuto } from "./consulta-cnpj";
import { useEscritor } from "./useEscritor";
import { digits } from "./format";
import { caberNoCadastro, normalizarReceita } from "./consulta-cnpj-mapa";

/** Uma «parte» de documento fiscal: destinatário, tomador, local de retirada ou de entrega. */
export type Parte = { documento?: string; nome?: string; cep?: string; logradouro?: string; numero?: string; complemento?: string; bairro?: string; cidade?: string; uf?: string; codigo_municipio?: string; telefone?: string; email?: string };

/**
 * CNPJ e CEP que se consultam sozinhos nos dados de uma parte (CNPJ-62): só preenche o que está vazio, ou o que a consulta (ou o cadastro
 * escolhido) tinha posto e ninguém mexeu, e desfaz exatamente isso quando o número que preencheu sai. `aplicar` recebe só o que muda.
 */
export function useParteAuto<T extends Parte>(
  valor: T,
  aplicar: (mudancas: Partial<T>) => void,
  o: {
    nome?: number;
    email?: number;
    semCodigoMunicipio?: boolean;
    aoFalharCEP?: (erro: unknown) => void;
    /** O que um campo volta a ser quando o dado que veio do cadastro sai (senão, vazio). */
    padroes?: Partial<T>;
    /** O que desliga o cadastro escolhido quando entra outro documento. */
    soltar?: Partial<T>;
  } = {},
) {
  const v = useRef(valor);
  v.current = valor;
  const escolhido = useRef(false);
  const escritor = useEscritor<T>(v, aplicar);
  const comCidade = (ibge?: string) => (m: Record<string, unknown>) => {
    if (ibge === undefined) return m;
    const atual = { cidade: v.current.cidade ?? "", uf: v.current.uf ?? "", codigo_municipio: v.current.codigo_municipio ?? "" };
    return comCodigoDaCidade(atual, m as Parte, ibge) as Record<string, unknown>;
  };
  const cnpj = useCnpjAuto({
    aoAchar: (receita) => {
      const r = normalizarReceita(receita);
      const { codigo_ibge, ...endereco } = r.endereco;
      const d = caberNoCadastro({ ...endereco, razao_social: r.razao_social, email: r.email, telefone: r.telefone });
      const { razao_social, email, ...resto } = d;
      const novo = { ...resto, nome: razao_social?.slice(0, o.nome), email: email?.slice(0, o.email), codigo_municipio: codigo_ibge };
      escritor.preencher(novo, [BLOCO_ENDERECO]);
    },
    aoSair: () => {
      escritor.desfazer("documento", o.padroes as Record<string, unknown>);
      if (!escolhido.current) return;
      escolhido.current = false;
      if (o.soltar) aplicar(o.soltar);
      v.current = { ...v.current, ...o.soltar };
    },
  });
  const cep = useCepAuto({
    aoAchar: (r, lido) => {
      if (digits(v.current.cep) !== lido) return;
      escritor.preencherCEP(r, comCidade(o.semCodigoMunicipio ? undefined : r.codigo_ibge));
    },
    aoFalhar: (erro, lido) => {
      if (digits(v.current.cep) === lido) escritor.cepFalhou(lido);
      o.aoFalharCEP?.(erro);
    },
    aoSair: () => escritor.desfazer("cep"),
  });
  const reiniciar = () => {
    escolhido.current = false;
    escritor.esquecer();
    cnpj.esquecer();
    cep.esquecer();
  };
  return {
    estado: cnpj.estado(valor.documento ?? ""),
    digitarDocumento: (texto: string) => cnpj.digitou(texto),
    digitarCEP: (texto: string) => cep.digitou(texto),
    buscarDeNovo: () => void cnpj.consultar(v.current.documento ?? ""),
    /** Formulário limpo. */
    reiniciar,
    /**
     * Um cadastro foi escolhido (ou veio gravado no rascunho): o documento dele não se consulta, e outro documento tira o que era dele e o
     * desliga. Cadastro sem documento não se desfaz: o número digitado depois só completa o que falta.
     */
    escolher: ({ documento, ...campos }: Partial<T>) => {
      reiniciar();
      if (!documento) return;
      escolhido.current = true;
      escritor.assumir(campos as Record<string, unknown>);
      cnpj.assumir(documento);
      cep.assumir(campos.cep ?? "");
    },
  };
}
