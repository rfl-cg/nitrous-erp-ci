// Regras compartilhadas de Descadastros e bloqueios (computador/tablet e celular, CEL-16B).
import type { Schemas } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useRef } from "react";
import { lerTodasAsPaginas, salvarCsv } from "../../lib/csv";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { api, useCan } from "../../lib/session";
import { estadoDaLista } from "../../ui/ErroCarregar";
import { useConfirm, useToast } from "../../ui/ui";
import { useExportarCsv } from "../../ui/useExportarCsv";

export type BloqueioEmail = Schemas["BloqueioMarketing"];

export const ROTA_BLOQUEIOS = "/marketing/bloqueios";

export const MOTIVOS_BLOQUEIO = [
  ["descadastro", "Descadastro"],
  ["devolvido", "Devolvido"],
  ["spam", "Spam"],
  ["pedido", "Pedido do cliente"],
  ["manual", "Manual"],
] as const;

export const ABAS_BLOQUEIO = [
  ["", "Todos"],
  ...MOTIVOS_BLOQUEIO.slice(0, 3),
  ["manual_pedido", "Manual e pedido"],
] as const;

export function rotuloMotivoBloqueio(motivo: string): string {
  return MOTIVOS_BLOQUEIO.find(([v]) => v === motivo)?.[1] ?? motivo;
}

export function mascararEmailBloqueio(item: Pick<BloqueioEmail, "email" | "motivo">): string {
  return item.motivo === "descadastro" ? item.email.replace(/^(.).*@/, "$1•••@") : item.email;
}

export function podeLiberarBloqueio(motivo: string): boolean {
  return motivo === "manual" || motivo === "devolvido";
}

export function useBloqueios({ protegido = false, confirmarLiberar = false }: { protegido?: boolean; confirmarLiberar?: boolean } = {}) {
  const pode = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node: confirmNode } = useConfirm();

  const [busca, setBusca] = useEstadoDaTela("mk-bloq:busca", "");
  const [motivo, setMotivo] = useEstadoDaTela("mk-bloq:motivo", "");
  const [pagina, setPagina] = useEstadoDaTela("mk-bloq:pagina", 1);
  const [emails, setEmails] = useEstadoDaTela("mk-bloq:emails", "");
  const [aberturaBloquear, setAberturaBloquear] = useEstadoDaTela("mk-bloq:abertura", 0);
  const [bloquearAberto, setBloquearAberto] = useEstadoDaTela("mk-bloq:folha-nova", false);

  const lista = useQuery({
    queryKey: ["mk-bloqueios", busca, motivo, pagina],
    queryFn: () => api.call(api.client.GET(ROTA_BLOQUEIOS, { params: { query: { q: busca, motivo, page: pagina } } })),
  });

  const estado = estadoDaLista(lista, !lista.data?.items?.length);
  const semRede = !lista.data && lista.isPaused && !lista.isError;

  const mut = useMutation({
    // no celular (protegido) o pedido nunca fica parado esperando o sinal para sair depois
    networkMode: protegido ? "always" : "online",
    mutationFn: (arg: { id?: string; listaEmails?: string[] }) =>
      arg.id
        ? api.call(api.client.DELETE("/marketing/bloqueios/{id}", { params: { path: { id: arg.id } } }))
        : api.call(api.client.POST(ROTA_BLOQUEIOS, { body: { emails: arg.listaEmails ?? [] } })),
    onSuccess: (_, arg) => {
      if (!arg.id) setEmails("");
      setPagina(1);
      void qc.invalidateQueries({ queryKey: ["mk-bloqueios"] });
      void qc.invalidateQueries({ queryKey: ["mk-contagem"] });
      void qc.invalidateQueries({ queryKey: ["mk-contagem-revisao"] });
    },
    onError: (erro) => toast(erro.message, "erro"),
  });

  const emailsRef = useRef(emails);
  emailsRef.current = emails;

  const acaoUnica = useAcaoUnicaDaTela("mk-bloq:acao", async (arg: { id?: string; listaEmails?: string[] }, aoConcluir?: () => void) => {
    try {
      await mut.mutateAsync(arg);
      aoConcluir?.();
    } catch {
      // erro já anunciado no toast
    }
  });

  const bloquear = async (texto?: string, aoConcluir?: () => void) => {
    const bruto = texto ?? emailsRef.current;
    const listaEmails = bruto
      .split(/[;,\n]/)
      .map((e) => e.trim())
      .filter(Boolean);
    await acaoUnica.executar({ listaEmails }, aoConcluir);
  };

  const liberar = async (item: BloqueioEmail, aoConcluir?: () => void) => {
    if (acaoUnica.ocupado) return;
    if (confirmarLiberar) {
      const ok = await confirm(
        "Liberar este e-mail?",
        `${item.email} voltará a poder receber promoções quando tiver consentimento ativo.`,
        "Liberar",
        false,
        "Cancelar",
        protegido,
      );
      if (!ok) return;
    }
    await acaoUnica.executar({ id: item.id }, aoConcluir);
  };

  const { exportar, exportando } = useExportarCsv(async () => {
    const itens = await lerTodasAsPaginas(
      (page, per_page) => api.call(api.client.GET(ROTA_BLOQUEIOS, { params: { query: { q: busca, motivo, page, per_page } } })),
      { porPagina: 100, avisar: toast },
    );
    const linhas = [
      ["E-mail", "Cliente", "Motivo", "Promoção", "Desde"],
      ...itens.map((item) => [item.email, item.cliente ?? "", rotuloMotivoBloqueio(item.motivo), item.promocao ?? "", item.criado_em]),
    ];
    salvarCsv(linhas, "bloqueios-promocoes.csv");
  }, "Não foi possível exportar os bloqueios.");

  const mudarBusca = useCallback(
    (v: string) => {
      setBusca(v);
      setPagina(1);
    },
    [setBusca, setPagina],
  );

  const mudarMotivo = useCallback(
    (v: string) => {
      setMotivo(v);
      setPagina(1);
    },
    [setMotivo, setPagina],
  );

  return {
    pode,
    busca,
    mudarBusca,
    motivo,
    mudarMotivo,
    pagina,
    setPagina,
    emails,
    setEmails,
    aberturaBloquear,
    bloquearAberto,
    setBloquearAberto,
    novaAberturaBloquear: () => setAberturaBloquear((n) => n + 1),
    lista,
    estado,
    semRede,
    ocupado: acaoUnica.ocupado || mut.isPending,
    bloquear,
    liberar,
    exportar,
    exportando,
    confirmNode,
  };
}
