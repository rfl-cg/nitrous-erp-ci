// Regras compartilhadas do editor de público de Marketing (computador/tablet e celular, CEL-16B).
import type { Schemas } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useMemo, useRef } from "react";
import { useDebouncedValor, usePaginaQueReinicia } from "../../lib/debounce";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { nomeDoMes } from "../../lib/datas";
import { novoId } from "../../lib/id";
import { api, useCan } from "../../lib/session";
import { useToast } from "../../ui/ui";

export type CondicaoPublico = Schemas["CondicaoPublicoMarketing"];
export type CriteriosPublico = Schemas["CondicoesPublicoMarketing"];
export type ContagemPublico = Schemas["ContagemPublicoMarketing"];

export const BASE_PUBLICOS = "/marketing/publicos";

export const TIPOS_CONDICAO: { value: CondicaoPublico["tipo"]; label: string }[] = [
  { value: "inativos", label: "Clientes inativos (N-03)" },
  { value: "produto", label: "Compraram produto" },
  { value: "grupo", label: "Compraram grupo de produtos" },
  { value: "tag_produto", label: "Compraram produtos com a tag" },
  { value: "aniversario", label: "Aniversariantes do mês" },
  { value: "cidade", label: "Cidade / UF" },
  { value: "etiqueta", label: "Etiquetas" },
  { value: "loja", label: "Loja da última compra" },
];

export const opcoesSelect = (itens: { id: string; nome: string }[] = []) =>
  itens.map(({ id, nome }) => ({ value: id, label: nome }));

export function condicaoCompleta(c: CondicaoPublico): boolean {
  switch (c.tipo) {
    case "inativos":
      return !!c.dias && c.dias <= 3650;
    case "produto":
    case "grupo":
    case "tag_produto":
      return !!c.id && !!c.meses && c.meses <= 120;
    case "cidade":
      return !!(c.cidade?.trim() || c.uf);
    case "etiqueta":
    case "loja":
    case "lote":
      return !!c.id;
    case "aniversario":
      return true;
  }
}

const ultimos = (meses: number) => (meses === 1 ? "no último mês" : `nos últimos ${meses} meses`);

export function descreverCondicao(c: CondicaoPublico): string {
  switch (c.tipo) {
    case "inativos":
      return c.dias ? `Sem compras há ${c.dias} ${c.dias === 1 ? "dia" : "dias"}` : "Clientes inativos";
    case "produto":
      return c.meses ? `Compraram produto ${ultimos(c.meses)}` : "Compraram produto";
    case "grupo":
      return c.meses ? `Compraram grupo de produtos ${ultimos(c.meses)}` : "Compraram grupo de produtos";
    case "tag_produto":
      return c.meses ? `Compraram produtos com a tag ${ultimos(c.meses)}` : "Compraram produtos com a tag";
    case "aniversario":
      return c.mes ? `Aniversariantes de ${nomeDoMes(c.mes - 1)}` : "Aniversariantes do mês atual";
    case "cidade":
      return [c.cidade?.trim(), c.uf].filter(Boolean).join(" / ") || "Cidade / UF";
    case "etiqueta":
      return "Clientes com etiqueta";
    case "loja":
      return "Loja da última compra";
    case "lote":
      return "Clientes de lote específico";
  }
}

export function descreverPublico(condicoes: readonly CondicaoPublico[], combinar: "e" | "ou"): string {
  if (!condicoes.length) return "Todos com consentimento";
  if (condicoes.length === 1) return descreverCondicao(condicoes[0]);
  const juncao = combinar === "ou" ? "qualquer uma" : "todas";
  return `${condicoes.length} condições (${juncao})`;
}

export function resumoExclusoesPublico(dados: Pick<ContagemPublico, "atendem" | "com_email" | "com_consentimento" | "fora_do_bloqueio" | "bloqueados" | "duplicados">): string {
  const semEmail = Math.max(0, dados.atendem - dados.com_email);
  const semConsentimento = Math.max(0, dados.com_email - dados.com_consentimento);
  const partes: string[] = [];
  if (semEmail > 0) partes.push(`${semEmail} sem e-mail válido`);
  if (semConsentimento > 0) partes.push(`${semConsentimento} sem consentimento ativo`);
  partes.push(bloqueadosEDuplicados(dados));
  return partes.join(" · ");
}

export function bloqueadosEDuplicados({ bloqueados, duplicados }: Pick<ContagemPublico, "bloqueados" | "duplicados">): string {
  return `${bloqueados} ${bloqueados === 1 ? "bloqueado" : "bloqueados"} · ${duplicados} ${duplicados === 1 ? "duplicado" : "duplicados"}`;
}

type EstadoPublico = {
  condicoes: { chave: string; valor: CondicaoPublico }[];
  combinar: "e" | "ou";
  tipo: CondicaoPublico["tipo"] | "";
  nome: string;
  busca: string;
  amostra: boolean;
};

export function usePublicoEditor({
  chave,
  inicial,
  atualizar,
}: {
  chave: string;
  inicial?: CriteriosPublico;
  atualizar?: (p: CriteriosPublico) => void;
}) {
  const pode = useCan();
  const toast = useToast();
  const qc = useQueryClient();

  const [estado, setEstado] = useEstadoDaTela<EstadoPublico>(chave, () => ({
    condicoes: (inicial?.condicoes ?? []).map((valor) => ({ chave: novoId(), valor })),
    combinar: inicial?.combinar ?? "e",
    tipo: "",
    nome: "",
    busca: "",
    amostra: false,
  }));

  const valores = useMemo(() => estado.condicoes.map(({ valor }) => valor), [estado.condicoes]);
  const pronto = useMemo(() => valores.every(condicaoCompleta), [valores]);
  const json = useMemo(() => JSON.stringify({ condicoes: valores, combinar: estado.combinar }), [valores, estado.combinar]);
  const criterios = useDebouncedValor(json, 250);
  const [pagina, setPagina] = usePaginaQueReinicia(criterios);

  useEffect(() => {
    atualizar?.(JSON.parse(json) as CriteriosPublico);
  }, [json, atualizar]);

  const lista = useQuery({
    queryKey: ["mk-publicos", estado.busca],
    queryFn: () => api.call(api.client.GET(BASE_PUBLICOS, { params: { query: { q: estado.busca, per_page: 100 } } })),
  });

  const contagem = useQuery({
    queryKey: ["mk-contagem", criterios, pagina],
    enabled: pronto && criterios === json,
    retry: false,
    queryFn: ({ signal }) =>
      api.call(
        api.client.POST("/marketing/publicos/contar", {
          params: { query: { page: pagina, per_page: 20 } },
          body: JSON.parse(criterios) as CriteriosPublico,
          signal,
        }),
      ),
  });

  const estadoRef = useRef(estado);
  estadoRef.current = estado;

  const mutSalvar = useMutation({
    mutationFn: (corpo: { nome: string; combinar: "e" | "ou"; condicoes: CondicaoPublico[] }) =>
      api.call(api.client.POST(BASE_PUBLICOS, { body: corpo })),
    onSuccess: () => {
      setEstado((e) => ({ ...e, nome: "" }));
      void qc.invalidateQueries({ queryKey: ["mk-publicos"] });
      toast("Público salvo.", "ok");
    },
    onError: (erro) => toast(erro.message, "erro"),
  });

  const acaoSalvar = useAcaoUnicaDaTela(`mk-publico-salvar:${chave}`, async () => {
    const atual = estadoRef.current;
    const vals = atual.condicoes.map((c) => c.valor);
    if (!atual.nome.trim() || !vals.every(condicaoCompleta)) return;
    await mutSalvar.mutateAsync({ nome: atual.nome, combinar: atual.combinar, condicoes: vals }).catch(() => undefined); // melhor-esforço: o aviso sai no onError
  });

  const adicionar = useCallback(() => {
    setEstado((e) => {
      if (!e.tipo || e.condicoes.length >= 20) return e;
      const padroes = { inativos: { dias: 60 }, produto: { meses: 12 }, grupo: { meses: 12 }, tag_produto: { meses: 12 } };
      const valor: CondicaoPublico = { tipo: e.tipo, ...padroes[e.tipo as keyof typeof padroes] };
      return { ...e, condicoes: [...e.condicoes, { chave: novoId(), valor }], tipo: "" };
    });
  }, [setEstado]);

  const remover = useCallback(
    (idChave: string) => {
      setEstado((e) => ({ ...e, condicoes: e.condicoes.filter((c) => c.chave !== idChave) }));
    },
    [setEstado],
  );

  const alterar = useCallback(
    (idChave: string, novo: CondicaoPublico) => {
      setEstado((e) => ({ ...e, condicoes: e.condicoes.map((c) => (c.chave === idChave ? { chave: idChave, valor: novo } : c)) }));
    },
    [setEstado],
  );

  const carregarSalvo = useCallback(
    (id: string) => {
      const p = lista.data?.items?.find((i) => i.id === id);
      if (!p) return;
      setEstado((e) => ({
        ...e,
        combinar: p.combinar,
        condicoes: p.condicoes.map((valor) => ({ valor, chave: novoId() })),
      }));
    },
    [lista.data?.items, setEstado],
  );

  const dados = pronto && json === criterios ? contagem.data : undefined;
  const semRedeLista = !lista.data && lista.isPaused && !lista.isError;
  const semRedeContagem = pronto && !contagem.data && contagem.isPaused && !contagem.isError;

  return {
    pode,
    condicoes: estado.condicoes,
    combinar: estado.combinar,
    tipo: estado.tipo,
    nome: estado.nome,
    busca: estado.busca,
    amostra: estado.amostra,
    valores,
    pronto,
    pagina,
    setPagina,
    lista,
    contagem,
    dados,
    semRedeLista,
    semRedeContagem,
    salvando: acaoSalvar.ocupado || mutSalvar.isPending,
    setCombinar: (combinar: "e" | "ou") => setEstado((e) => ({ ...e, combinar })),
    setTipo: (tipo: CondicaoPublico["tipo"] | "") => setEstado((e) => ({ ...e, tipo })),
    setNome: (nome: string) => setEstado((e) => ({ ...e, nome })),
    setBusca: (busca: string) => setEstado((e) => ({ ...e, busca })),
    alternarAmostra: () => setEstado((e) => ({ ...e, amostra: !e.amostra })),
    adicionar,
    remover,
    alterar,
    carregarSalvo,
    salvar: acaoSalvar.executar,
  };
}
