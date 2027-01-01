// Regras compartilhadas de Jornadas por gatilho (computador/tablet e celular, CEL-16B).
import type { Schemas } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useMemo, useRef } from "react";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { porcentagem } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { estadoDaLista } from "../../ui/ErroCarregar";
import { useConfirm, useToast } from "../../ui/ui";

export type JornadaMarketing = Schemas["JornadaMarketing"];
export type GatilhoJornada = JornadaMarketing["gatilho"];
export type RascunhoJornada = Schemas["SalvarJornadaMarketing"];

export const POR_PAGINA_JORNADAS = 15;
export const BASE_JORNADAS = "/marketing/jornadas";

export const GATILHOS_JORNADA: { value: GatilhoJornada; label: string }[] = [
  { value: "aniversario", label: "Aniversário do cliente" },
  { value: "pos_venda", label: "Pós-venda (dias depois da compra)" },
  { value: "reativacao", label: "Reativação (dias sem comprar)" },
];

export const novaJornada = (): RascunhoJornada => ({
  nome: "",
  gatilho: "aniversario",
  dias: 0,
  campanha_modelo_id: "",
  silencio_dias: 7,
});

export function descricaoDoGatilho(j: Pick<JornadaMarketing, "gatilho" | "dias">): string {
  switch (j.gatilho) {
    case "aniversario":
      return "No dia do aniversário";
    case "pos_venda":
      return `${j.dias} ${j.dias === 1 ? "dia" : "dias"} depois da compra`;
    case "reativacao":
      return `Quando completa ${j.dias} ${j.dias === 1 ? "dia" : "dias"} sem comprar`;
  }
}

export const percentualJornada = (n: number, total: number) => (total ? porcentagem(n / total) : "—");

export function useJornadas() {
  const can = useCan();
  const [busca, setBusca] = useEstadoDaTela("mk-jorn:busca", "");
  const [gatilho, setGatilho] = useEstadoDaTela<GatilhoJornada | "">("mk-jorn:gatilho", "");
  const [pagina, setPagina] = useEstadoDaTela("mk-jorn:pagina", 1);
  const [edicao, setEdicao] = useEstadoDaTela<(RascunhoJornada & { id?: string; ativa?: boolean }) | undefined>("mk-jorn:edicao", undefined);
  const [abertura, setAbertura] = useEstadoDaTela("mk-jorn:abertura", 0);

  const lista = useQuery({
    queryKey: ["mk-jornadas", busca, gatilho, pagina],
    refetchInterval: 15000,
    queryFn: () =>
      api.call(
        api.client.GET(BASE_JORNADAS, {
          params: { query: { q: busca, gatilho: gatilho || undefined, page: pagina, per_page: POR_PAGINA_JORNADAS } },
        }),
      ),
  });

  const abrirNova = useCallback(() => {
    setAbertura((n) => n + 1);
    setEdicao(novaJornada());
  }, [setAbertura, setEdicao]);

  const abrirEdicao = useCallback(
    (j: JornadaMarketing) => {
      setAbertura((n) => n + 1);
      setEdicao({ ...j });
    },
    [setAbertura, setEdicao],
  );

  const fecharEdicao = useCallback(() => {
    setAbertura((n) => n + 1);
    setEdicao(undefined);
  }, [setAbertura, setEdicao]);

  const mudarBusca = useCallback(
    (v: string) => {
      setBusca(v);
      setPagina(1);
    },
    [setBusca, setPagina],
  );

  const mudarGatilho = useCallback(
    (v: GatilhoJornada | "") => {
      setGatilho(v);
      setPagina(1);
    },
    [setGatilho, setPagina],
  );

  const estado = estadoDaLista(lista, lista.data?.total === 0);
  const semRede = !lista.data && lista.isPaused && !lista.isError;

  return {
    can,
    busca,
    mudarBusca,
    gatilho,
    mudarGatilho,
    pagina,
    setPagina,
    edicao,
    abertura,
    abrirNova,
    abrirEdicao,
    fecharEdicao,
    lista,
    estado,
    semRede,
  };
}

export function useJornadaAcoes({ id, protegido = false }: { id: string; protegido?: boolean }) {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node: confirmNode } = useConfirm();

  const mut = useMutation({
    networkMode: protegido ? "always" : "online",
    mutationFn: ({ id, acao }: { id: string; acao: "ativar" | "desativar" }) =>
      api.call(api.client.POST(`/marketing/jornadas/{id}/${acao}`, { params: { path: { id } } })),
    onSuccess: (_, { acao }) => {
      void qc.invalidateQueries({ queryKey: ["mk-jornadas"] });
      toast(acao === "ativar" ? "Jornada ativada." : "Jornada desativada.", "ok");
    },
    onError: (e) => toast(e.message, "erro"),
  });

  const acaoUnica = useAcaoUnicaDaTela(`mk-jorn:alternar:${id}`, async (id: string, acao: "ativar" | "desativar", aoConcluir?: () => void) => {
    try {
      await mut.mutateAsync({ id, acao });
      aoConcluir?.();
    } catch {
      // erro já anunciado no toast
    }
  });

  const alternar = async (j: JornadaMarketing, aoConcluir?: () => void) => {
    if (acaoUnica.ocupado) return;
    // no celular a pergunta diz qual jornada, o canal, o modelo e o gatilho
    const qual = protegido ? `Jornada «${j.nome}». Canal: e-mail. Modelo: ${j.campanha_modelo_nome || "—"}. Gatilho: ${descricaoDoGatilho(j)}. ` : "";
    if (j.ativa) {
      const ok = await confirm(
        "Desativar a jornada?",
        qual + "A jornada deixa de criar envios e os pendentes na fila são cancelados. Os participantes continuam registrados.",
        "Desativar",
        true,
        "Cancelar",
        protegido,
      );
      if (!ok) return;
      await acaoUnica.executar(j.id, "desativar", aoConcluir);
    } else {
      const ok = await confirm(
        "Ativar a jornada?",
        qual + "A partir de agora, diariamente os clientes que atenderem ao gatilho entram na fila de e-mails (sem considerar o passado). Confira o modelo antes.",
        "Ativar",
        false,
        "Cancelar",
        protegido,
      );
      if (!ok) return;
      await acaoUnica.executar(j.id, "ativar", aoConcluir);
    }
  };

  return {
    alternar,
    ocupado: acaoUnica.ocupado || mut.isPending,
    confirmNode,
  };
}

export function useJornadaEditor({
  inicial,
  abertura,
  fechar,
  protegido = false,
}: {
  inicial: RascunhoJornada & { id?: string; ativa?: boolean };
  abertura: number;
  fechar: () => void;
  protegido?: boolean;
}) {
  const qc = useQueryClient();
  const toast = useToast();
  const chave = `mk-jorn-ed:${abertura}`;
  const inicialJson = useMemo(() => JSON.stringify(inicial), [inicial]);
  const [form, setForm] = useEstadoDaTela(chave, () => inicial);
  const formRef = useRef(form);
  formRef.current = form;

  // erro-silencioso: quem mostra o erro são as telas (computador e celular), com ErroOpcoes
  const modelos = useQuery({
    queryKey: ["mk-jornada-modelos"],
    queryFn: () => api.call(api.client.GET("/marketing/campanhas", { params: { query: { per_page: 100, order: "desc" } } })),
  });

  // fechada antes da resposta, a gravação que chega depois não fecha a janela aberta em seguida
  const [aberta] = useEstadoDaTela(`${chave}:aberta`, () => ({ sim: true }));

  const mut = useMutation({
    networkMode: protegido ? "always" : "online",
    mutationFn: (atual: RascunhoJornada) => {
      const body: RascunhoJornada = {
        nome: atual.nome.trim(),
        gatilho: atual.gatilho,
        dias: atual.gatilho === "aniversario" ? 0 : atual.dias ?? 0,
        campanha_modelo_id: atual.campanha_modelo_id,
        silencio_dias: atual.silencio_dias,
        versao: atual.versao,
      };
      return inicial.id
        ? api.call(api.client.PUT("/marketing/jornadas/{id}", { params: { path: { id: inicial.id } }, body }))
        : api.call(api.client.POST(BASE_JORNADAS, { body }));
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["mk-jornadas"] });
      toast(inicial.id ? "Jornada salva." : "Jornada criada desativada. Ative quando estiver pronta.", "ok");
      if (aberta.sim) fechar();
    },
    onError: (e) => toast(e.message, "erro"),
  });

  const acaoSalvar = useAcaoUnicaDaTela(`mk-jorn-salvar:${abertura}`, async () => {
    const atual = formRef.current;
    const precisaDias = atual.gatilho !== "aniversario";
    const valido = !!atual.nome.trim() && !!atual.campanha_modelo_id && (!precisaDias || (!!atual.dias && atual.dias >= 1));
    if (!valido) return;
    await mut.mutateAsync(atual).catch(() => undefined); // melhor-esforço: o aviso sai no onError
  });

  const usaDias = form.gatilho !== "aniversario";
  const ligada = !!inicial.ativa;
  const pronto = !!form.nome.trim() && !!form.campanha_modelo_id && (!usaDias || (!!form.dias && form.dias >= 1));
  const sujo = JSON.stringify(form) !== inicialJson;

  return {
    form,
    setForm,
    modelos,
    usaDias,
    ligada,
    pronto,
    sujo,
    salvando: acaoSalvar.ocupado || mut.isPending,
    salvar: acaoSalvar.executar,
    descartar: () => {
      aberta.sim = false;
      fechar();
    },
  };
}
