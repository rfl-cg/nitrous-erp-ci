// Hooks e constantes compartilhados das entregas no campo (`/campo/entregas` e `/campo/entregas/$id`).
// Usados tanto na visão de tablet/computador (`Entregas.tsx`) quanto na visão do celular (`EntregasCelular.tsx`, CEL-07).
// Todas as gravações offline passam por `lib/offline/entregas.ts` (chave `entregas-cargas`, fila `tipo: "entrega"`), sem mudar formato.
import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";
import { contagem, horaBR } from "../../lib/format";
import { arred, qtd as qtdTexto } from "../../lib/numeros";
import type { Escopo } from "../../lib/offline/armazem";
import { aoMudarCargas, cargasLocais, entregasEmRevisao, guardarCarga, proximoSeparado, registrar, resumoSeparacao, sincronizarEntregas, textoBipe, type Carga, type Parada } from "../../lib/offline/entregas";
import { aoMudarFila, type ItemFila } from "../../lib/offline/fila";
import { useRede } from "../../lib/offline/rede";
import { reduzirFoto } from "../../lib/reduzir-foto";
import { api, useMe } from "../../lib/session";
import { useAvisarFalha } from "../../ui/useAvisarFalha";
import { useConfirm, useToast } from "../../ui/ui";
import { acharLinha, lerPonto, nomeLinha } from "./entregas-apoio";

export const STATUS_CARGA: Record<string, string> = { separando: "Separando", pronta: "Carga pronta", em_rota: "Em rota", concluida: "Concluída", cancelada: "Cancelada" };
export const STATUS_PARADA: Record<string, string> = { pendente: "A entregar", chegou: "No local", entregue: "Entregue", nao_entregue: "Não entregue", adiada: "Adiada" };
export const SEM_SINAL = "Sem conexão: a montagem da carga exige o sistema";

export const horaEntrega = (iso?: string | null) => horaBR(iso, { vazio: "" });
export const nItensEntrega = (n: number) => contagem(n, "linha", "linhas");

/** As cargas do aparelho (cópia local) e a atualização com o servidor quando há sinal. */
export function useCargas(e: Escopo | undefined) {
  const [cargas, setCargas] = useState<Carga[] | null>(null);
  const rede = useRede();
  const chave = e ? `${e.user_id}:${e.loja_id}` : "";
  useEffect(() => {
    if (!e) return;
    let vivo = true;
    const ler = () => void cargasLocais(e).then((l) => vivo && setCargas(l));
    ler();
    const solta = aoMudarCargas(ler);
    return () => {
      vivo = false;
      solta();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- chave resume o escopo; o objeto e muda a cada render
  }, [chave]);
  useEffect(() => {
    // melhor-esforço: se não atualizou, a tela segue com as cargas guardadas no aparelho; tenta novamente quando o sinal voltar ou ao reabrir
    if (e && rede.online) void sincronizarEntregas(e).catch(() => undefined);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- chave resume o escopo; o objeto e muda a cada render
  }, [chave, rede.online]);
  return cargas;
}

export function useRevisaoEntregas(e: Escopo | undefined) {
  const [itens, setItens] = useState<ItemFila[]>([]);
  const chave = e ? `${e.user_id}:${e.loja_id}` : "";
  useEffect(() => {
    if (!e) return;
    let vivo = true;
    const ler = () => void entregasEmRevisao(e).then((l) => vivo && setItens(l));
    ler();
    const solta = aoMudarFila(ler);
    return () => {
      vivo = false;
      solta();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- chave resume o escopo; o objeto e muda a cada render
  }, [chave]);
  return itens;
}

export const useElegiveisCampoQuery = () =>
  useQuery({ queryKey: ["entregas", "elegiveis"], queryFn: () => api.call(api.client.GET("/entregas/elegiveis", { params: { query: { per_page: 100 } } })) });

export function useNovaCargaCampo(e: Escopo, itens: Array<{ pedido_id: string; total: string; a_receber_sugerido: string }>, onCriada: (c: Carga) => void) {
  const { data: me } = useMe();
  const toast = useToast();
  const [escolhidas, setEscolhidas] = useState<Record<string, boolean>>({});
  const [receber, setReceber] = useState<Record<string, boolean>>({});
  const [entregador, setEntregador] = useState(me?.funcionario_id ?? "");
  const [salvando, setSalvando] = useState(false);
  const enviar = useIntencao(); // ROB-48: o segundo toque em «Separar a carga» reusa a chave e não monta outra carga
  const marcadas = itens.filter((v) => escolhidas[v.pedido_id]);
  const total = marcadas.reduce((a, v) => a + Number(v.total), 0);

  const criar = async () => {
    setSalvando(true);
    try {
      const body = { entregador_id: entregador || undefined, paradas: marcadas.map((v) => ({ pedido_id: v.pedido_id, receber: receber[v.pedido_id] ?? Number(v.a_receber_sugerido) > 0 })) };
      const c = await enviar(body, (chave) => api.call(api.client.POST("/entregas", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      await guardarCarga(e, { ...c, montada_aqui: true });
      onCriada(c);
    } catch (x) {
      toast((x as Error).message || "Não foi possível montar a carga.", "erro");
    } finally {
      setSalvando(false);
    }
  };

  return { escolhidas, setEscolhidas, receber, setReceber, entregador, setEntregador, marcadas, total, salvando, criar };
}

export function useSepararCarga(e: Escopo, carga: Carga, aoRota: () => void) {
  const toast = useToast();
  const avisar = useAvisarFalha(); // ROB-90: o aparelho que não guardou a ação avisa; nada de «registrado» sem estar na fila
  const { confirm, node } = useConfirm();
  const [leitor, setLeitor] = useState(false);
  const resumo = resumoSeparacao(carga);
  const emRota = carga.status === "em_rota" || carga.status === "concluida";
  const cargaRef = useRef(carga);
  cargaRef.current = carga;

  const ajustar = (id: string, valor: number) =>
    void avisar(() => registrar(e, carga.id, { tipo: "separar", itens: [{ id, separado: arred(Math.max(0, valor), 3) }] }).then(() => undefined), "Não foi possível registrar a separação.")();

  const lerCodigo = (lido: string) => {
    const r = acharLinha(cargaRef.current, lido);
    if (!r.conhecido) return { ok: false, texto: `Código ${r.codigo} não está nesta carga.` };
    if (!r.linha) return { ok: false, texto: `Todas as unidades deste produto já foram separadas (${r.codigo}).` };
    const i = r.linha.ref;
    const antes = Number(i.separado);
    const novo = proximoSeparado(antes, Number(i.quantidade), 1); // ROB-95 e ROB-98
    void avisar(() => registrar(e, cargaRef.current.id, { tipo: "separar", itens: [{ id: i.id, separado: novo }] }).then(() => undefined), "Não foi possível registrar a separação.")();
    return { ok: true, texto: textoBipe(nomeLinha(i), antes, novo, Number(i.quantidade)) };
  };

  const papel = avisar(async () => {
    const ok = await confirm(
      "Conferência no papel concluída?",
      `As ${nItensEntrega(resumo.linhas)} (${qtdTexto(resumo.total)} unidades) são marcadas como separadas por você, às ${horaEntrega(new Date().toISOString())}. Se faltar algum item, ajuste a linha antes de sair.`,
      "Marcar todos e ir para a rota",
    );
    if (!ok) return;
    await registrar(e, carga.id, { tipo: "papel" });
    toast("Todos os itens marcados como separados");
    aoRota();
  }, "Não foi possível marcar a separação.");

  return { leitor, setLeitor, resumo, emRota, ajustar, lerCodigo, papel, confirmNode: node };
}

export function useFalhaEntrega(e: Escopo, carga: Carga, parada: Parada, onFim: () => void) {
  const toast = useToast();
  const avisar = useAvisarFalha();
  const [motivo, setMotivo] = useState("");
  const [depois, setDepois] = useState<"tentar_hoje" | "voltar">("tentar_hoje");
  const [foto, setFoto] = useState<string | null>(null);
  const [salvando, setSalvando] = useState(false);

  const registrarFalha = avisar(async () => {
    if (!motivo || salvando) return;
    setSalvando(true);
    try {
      await registrar(e, carga.id, { tipo: "nao-entregue", parada: parada.id, motivo, depois, foto: foto ?? undefined, ponto: await lerPonto() });
      toast(depois === "voltar" ? "Registrado: a mercadoria será devolvida" : "Registrado: transferido para o fim da rota");
      onFim();
    } finally {
      setSalvando(false);
    }
  }, "Não foi possível registrar a ocorrência.");

  const trocarFoto = async (f?: File) => {
    if (!f) return;
    try {
      setFoto(await reduzirFoto(f));
    } catch {
      toast("Não foi possível ler a foto. Tire outra ou prossiga sem ela.", "erro");
    }
  };

  return { motivo, setMotivo, depois, setDepois, foto, salvando, registrarFalha, trocarFoto };
}
