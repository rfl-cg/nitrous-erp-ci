// Regras e estado compartilhados do Portal do contador (/contador/**) entre desktop e celular (CEL-15B, regra 8).
import type { Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { abrirEmpresa, apiConta, apiEmpresa, temConta } from "../../lib/contador";
import { mesAnterior, mesISO } from "../../lib/datas";
import { ehSemPermissao, ehStatus, msgErro } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { opcoesFalharam } from "../../ui/ErroCarregar";
import { useConfirm, useToast } from "../../ui/ui";
import { corpoDaApuracao, erroDaApuracao, semDadosUF, type DadosUF } from "./ApuracaoUF";
import { useEncerrarSessaoDaConta } from "./useEncerrarSessaoDaConta";

export const MSG_PADRAO_CONTADOR = "Não foi possível concluir. Tente novamente.";

/** Mês anterior em AAAA-MM: o que o contador fecha. */
export const mesPassadoContador = () => mesAnterior(mesISO(new Date(), null));

export type AbaPortal = "arquivos" | "sped" | "conferencia" | "plano" | "pendencias" | "fechamento";

export const ABAS_PORTAL: [AbaPortal, string][] = [
  ["arquivos", "Arquivos"],
  ["sped", "SPED"],
  ["conferencia", "Conferência"],
  ["plano", "Plano de contas"],
  ["pendencias", "Pendências"],
  ["fechamento", "Fechamento"],
];

export const rotuloXML: Record<string, [string, string]> = {
  pendente: ["Pendente", "warn"],
  pronto: ["Pronto", "ok"],
  sem_notas: ["Sem notas", ""],
};

export const rotuloSped: Record<string, [string, string]> = {
  pendente: ["Não gerado", "warn"],
  gerado: ["Gerado", "ok"],
  bloqueado: ["Com pendências", "bad"],
};

export type ResumoPortal = Schemas["ContadorResumoEmpresa"];

export function useSairContador() {
  const encerrar = useEncerrarSessaoDaConta();
  const { executar: sair, ocupado: saindo } = useAcaoUnicaDaTela("contador:sair", async () => {
    try {
      await apiConta.call(apiConta.client.POST("/contador/sair", {}));
    } catch {
      // a sessão já acabou
    }
    encerrar({ limparCache: true });
  });
  return { sair, saindo };
}

export function useContadorCarteira() {
  const nav = useNavigate();
  const encerrar = useEncerrarSessaoDaConta();
  const [mes, setMes] = useEstadoDaTela("contador-carteira:mes", mesPassadoContador);
  useEffect(() => {
    if (!temConta()) void nav({ to: "/contador/entrar" });
  }, [nav]);
  const carteira = useQuery({
    queryKey: ["contador-carteira", mes],
    queryFn: () => apiConta.call(apiConta.client.GET("/contador/carteira", { params: { query: { competencia: mes } } })),
    enabled: temConta(),
  });
  useEffect(() => {
    if (ehStatus(carteira.error, 401)) encerrar();
  }, [carteira.error, encerrar]);
  return { nav, mes, setMes, carteira };
}

export function useContadorEmpresa(tenantId: string) {
  const nav = useNavigate();
  const encerrar = useEncerrarSessaoDaConta();
  const mesUrl = new URLSearchParams(window.location.search).get("mes") || "";
  const [mes, setMes] = useEstadoDaTela(`contador-emp:${tenantId}:mes`, () => mesUrl || mesPassadoContador());
  useReiniciarNaTela(`contador-emp:${tenantId}:mes-url`, mesUrl, () => {
    if (mesUrl) setMes(mesUrl);
  });
  const [aba, setAba] = useEstadoDaTela<AbaPortal>(`contador-emp:${tenantId}:aba`, "arquivos");
  const [pronto, setPronto] = useState(false);
  const [recusado, setRecusado] = useState("");
  const [falhaAbrir, setFalhaAbrir] = useState<unknown>(null);
  const [tentativa, setTentativa] = useState(0);

  useEffect(() => {
    if (!temConta()) {
      void nav({ to: "/contador/entrar" });
      return;
    }
    let vivo = true;
    setFalhaAbrir(null);
    abrirEmpresa(tenantId).then(
      (t) => {
        if (vivo) {
          if (t) setPronto(true);
          else setRecusado("Esta empresa não está mais na sua carteira.");
        }
      },
      (e: unknown) => {
        if (vivo) setFalhaAbrir(e);
      },
    );
    return () => {
      vivo = false;
    };
  }, [tenantId, nav, tentativa]);

  const resumo = useQuery({
    queryKey: ["contador-resumo", tenantId, mes],
    queryFn: () => apiEmpresa.call(apiEmpresa.client.GET("/contador/resumo", { params: { query: { competencia: mes } } })),
    enabled: pronto,
    retry: false,
  });

  useEffect(() => {
    if (ehSemPermissao(resumo.error)) setRecusado("O acesso a esta empresa foi encerrado pela empresa.");
  }, [resumo.error]);

  const sessaoVencida = ehStatus(falhaAbrir, 401) || ehStatus(resumo.error, 401);
  useEffect(() => {
    if (sessaoVencida) encerrar();
  }, [sessaoVencida, encerrar]);

  const tentarDeNovoAbrir = () => setTentativa((n) => n + 1);

  return { nav, mes, setMes, aba, setAba, recusado, falhaAbrir, tentarDeNovoAbrir, resumo };
}

export function useRefazerResumoContador() {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ queryKey: ["contador-resumo"] });
}

export function useContadorArquivos(mes: string, resumo: ResumoPortal) {
  const toast = useToast();
  const refazer = useRefazerResumoContador();
  const [erro, setErro] = useEstadoDaTela(`contador-arq:${resumo.empresa}:${mes}:erro`, "");
  // erro-silencioso: quem usa o hook trata a falha com estadoDaLista + ErroCarregar
  const pacotes = useQuery({
    queryKey: ["contador-pacotes", resumo.empresa, mes],
    queryFn: () => apiEmpresa.call(apiEmpresa.client.GET("/contador/pacotes")),
    refetchInterval: (q) => (q.state.data?.some((p) => p.status === "gerando") ? 2000 : false),
  });
  const pode = resumo.escopos.includes("contab.arquivos.gerar");
  const doMes = pacotes.data?.filter((p) => p.mes === mes) ?? [];

  const { executar: gerarPacote, ocupado: gerandoPacote } = useAcaoUnicaDaTela(`contador-arq:pacote:${resumo.empresa}:${mes}`, async () => {
    setErro("");
    try {
      await apiEmpresa.call(apiEmpresa.client.POST("/contador/pacotes", { body: { mes } }));
      await pacotes.refetch();
      toast("Pacote em preparo.");
    } catch (e) {
      setErro(msgErro(e, MSG_PADRAO_CONTADOR));
    }
  });

  const { executar: exportar, ocupado: exportando } = useAcaoUnicaDaTela(`contador-arq:exportar:${resumo.empresa}:${mes}`, async () => {
    setErro("");
    try {
      await apiEmpresa.call(apiEmpresa.client.POST("/contador/exportacoes", { body: { competencia: mes } }));
      await refazer();
      toast("Exportação gerada.");
    } catch (e) {
      setErro(msgErro(e, MSG_PADRAO_CONTADOR));
    }
  });

  const exportacoes = resumo.geracoes.filter((g) => g.tipo === "exportacao_generica");
  return { erro, pacotes, pode, doMes, gerarPacote, gerandoPacote, exportar, exportando, exportacoes };
}

export function useContadorSped(mes: string, resumo: ResumoPortal) {
  const toast = useToast();
  const refazer = useRefazerResumoContador();
  const k = `contador-sped:${resumo.empresa}:${mes}`;
  const [erro, setErro] = useEstadoDaTela(`${k}:erro`, "");
  const [loja, setLoja] = useEstadoDaTela(`${k}:loja`, resumo.lojas[0]?.id ?? "");
  const [inv, setInv] = useEstadoDaTela(`${k}:inv`, mes.endsWith("-02"));
  const [codRec, setCodRec] = useEstadoDaTela(`${k}:codRec`, "");
  const [venc, setVenc] = useEstadoDaTela(`${k}:venc`, "");
  const [vencFecep, setVencFecep] = useEstadoDaTela(`${k}:vencFecep`, "");
  const [saldo, setSaldo] = useEstadoDaTela(`${k}:saldo`, "");
  const [porUF, setPorUF] = useEstadoDaTela<DadosUF>(`${k}:porUF`, semDadosUF);
  const [ultimo, setUltimo] = useState<ResumoPortal["geracoes"][number] | null>(null);

  const pode = resumo.escopos.includes("contab.arquivos.gerar") && resumo.escopos.includes("contab.notas.ver");
  const apuraUF = resumo.lojas.find((l) => l.id === loja)?.efd_difal_st ?? false;
  const dispensada = resumo.lojas.find((l) => l.id === loja)?.efd_dispensada ?? false;
  const corpo = () => ({
    competencia: mes, loja_id: loja, incluir_inventario: inv, cod_receita: codRec,
    vencimento: venc, vencimento_fecep: vencFecep, saldo_credor_anterior: saldo,
    ...(apuraUF ? corpoDaApuracao(porUF) : {}),
  });

  const { executar: rodar, ocupado: rodando } = useAcaoUnicaDaTela(`${k}:rodar`, async (gerar: boolean) => {
    const falta = apuraUF ? erroDaApuracao(porUF) : "";
    setErro(falta);
    if (falta) return;
    try {
      const g = await apiEmpresa.call(
        gerar
          ? apiEmpresa.client.POST("/contador/sped/icms-ipi", { body: corpo() })
          : apiEmpresa.client.POST("/contador/sped/checar", { body: corpo() }),
      );
      setUltimo(g);
      await refazer();
      toast(gerar ? (g.gerado ? "SPED gerado." : "O SPED não foi gerado: há pendências.") : "Checagem concluída.");
    } catch (e) {
      setErro(msgErro(e, MSG_PADRAO_CONTADOR));
    }
  });

  const { executar: marcar, ocupado: marcando } = useAcaoUnicaDaTela(`${k}:marcar`, async (id: string, validado: boolean) => {
    try {
      await apiEmpresa.call(apiEmpresa.client.PATCH("/contador/arquivos/{id}/validacao", { params: { path: { id } }, body: { validado } }));
      await refazer();
    } catch (e) {
      setErro(msgErro(e, MSG_PADRAO_CONTADOR));
    }
  });

  const mostrado = ultimo ?? resumo.geracoes.find((g) => g.tipo === "sped_icms_ipi") ?? null;
  const apuracao = mostrado?.resumo as Record<string, string> | undefined;
  return { erro, loja, setLoja, inv, setInv, codRec, setCodRec, venc, setVenc, vencFecep, setVencFecep, saldo, setSaldo, porUF, setPorUF, pode, apuraUF, dispensada, rodar, rodando, marcar, marcando, mostrado, apuracao };
}

export function useContadorSpedContrib(mes: string, resumo: ResumoPortal) {
  const toast = useToast();
  const refazer = useRefazerResumoContador();
  const k = `contador-contrib:${resumo.empresa}:${mes}`;
  const [erro, setErro] = useEstadoDaTela(`${k}:erro`, "");
  const [contas, setContas] = useEstadoDaTela(`${k}:contas`, { receita: "", servicos: "", compras: "", despesa: "" });
  const [nat, setNat] = useEstadoDaTela<Record<string, string>>(`${k}:nat`, {});
  const [escolhas, setEscolhas] = useEstadoDaTela<Record<string, string>>(`${k}:escolhas`, {});
  const [ultimo, setUltimo] = useState<ResumoPortal["geracoes"][number] | null>(null);

  const pode = resumo.escopos.includes("contab.arquivos.gerar") && resumo.escopos.includes("contab.notas.ver");
  const podeCats = pode && resumo.escopos.includes("contab.financeiro.ver");
  // erro-silencioso: quem usa o hook trata a falha com ErroOpcoes
  const cats = useQuery({
    queryKey: ["contador-contrib-categorias", resumo.empresa],
    queryFn: () => apiEmpresa.call(apiEmpresa.client.GET("/contador/sped/contribuicoes/categorias", {})),
    enabled: podeCats,
    retry: false,
  });
  const regras = useQuery({
    queryKey: ["contador-contrib-regras", resumo.empresa],
    queryFn: () => apiEmpresa.call(apiEmpresa.client.GET("/contador/sped/contribuicoes/regras", {})),
    enabled: pode,
    retry: false,
  });
  const regrasFalhou = opcoesFalharam(regras);

  useEffect(() => {
    if (regras.data) setEscolhas(Object.fromEntries(regras.data.map((x) => [x.plano_conta_id, x.nat_bc_cred])));
  }, [regras.data, setEscolhas]);

  const corpo = () => ({
    competencia: mes, conta_receita: contas.receita, conta_servicos: contas.servicos,
    conta_compras: contas.compras, conta_despesa: contas.despesa,
    naturezas_receita: Object.fromEntries(Object.entries(nat).filter(([, v]) => v.trim())),
    regras_f100: Object.entries(escolhas).map(([plano_conta_id, nat_bc_cred]) => ({ plano_conta_id, nat_bc_cred })),
  });

  const { executar: rodar, ocupado: rodando } = useAcaoUnicaDaTela(`${k}:rodar`, async (gerar: boolean) => {
    setErro("");
    try {
      const g = await apiEmpresa.call(
        gerar
          ? apiEmpresa.client.POST("/contador/sped/contribuicoes", { body: corpo() })
          : apiEmpresa.client.POST("/contador/sped/contribuicoes/checar", { body: corpo() }),
      );
      setUltimo(g);
      await refazer();
      toast(gerar ? (g.gerado ? "EFD Contribuições gerada." : "O arquivo não foi gerado: há pendências.") : "Checagem concluída.");
    } catch (e) {
      setErro(msgErro(e));
    }
  });

  const { executar: marcar, ocupado: marcando } = useAcaoUnicaDaTela(`${k}:marcar`, async (id: string, validado: boolean) => {
    try {
      await apiEmpresa.call(apiEmpresa.client.PATCH("/contador/arquivos/{id}/validacao", { params: { path: { id } }, body: { validado } }));
      await refazer();
    } catch (e) {
      setErro(msgErro(e));
    }
  });

  const mostrado = ultimo ?? resumo.geracoes.find((g) => g.tipo === "sped_contribuicoes") ?? null;
  const ap = mostrado?.resumo as Record<string, string> | undefined;
  return { erro, contas, setContas, nat, setNat, escolhas, setEscolhas, pode, podeCats, cats, regras, regrasFalhou, rodar, rodando, marcar, marcando, mostrado, ap };
}

export function useContadorFechamento(mes: string, resumo: ResumoPortal, celular = false) {
  const toast = useToast();
  const refazer = useRefazerResumoContador();
  const { confirm, node } = useConfirm();
  const k = `contador-fech:${resumo.empresa}:${mes}`;
  const [erro, setErro] = useEstadoDaTela(`${k}:erro`, "");
  const [avisos, setAvisos] = useEstadoDaTela<{ codigo: string; texto: string }[]>(`${k}:avisos`, []);
  const [motivo, setMotivo] = useEstadoDaTela(`${k}:motivo`, "");
  const pode = resumo.escopos.includes("contab.periodo.fechar");

  const { executar: executarFechar, ocupado: fechando } = useAcaoUnicaDaTela(`${k}:fechar`, async (confirmar: boolean) => {
    setErro("");
    try {
      const r = await apiEmpresa.call(apiEmpresa.client.POST("/contador/periodos/fechar", { body: { competencia: mes, confirmar } }));
      setAvisos(r.avisos);
      if (r.fechado) {
        setAvisos([]);
        setErro("");
        toast("Período fechado.");
        await refazer();
      }
    } catch (e) {
      setErro(msgErro(e, MSG_PADRAO_CONTADOR));
    }
  });

  const fechar = async (confirmar = false) => {
    if (celular) {
      const titulo = confirmar ? "Fechar o período com pendências?" : "Fechar o período?";
      const texto = confirmar
        ? "Existem pendências neste mês. Fechar bloqueia vendas, compras, financeiro e estoque na empresa até o último dia do mês."
        : "Fechar o mês bloqueia vendas, compras, financeiro e estoque na empresa até o último dia do mês.";
      if (!(await confirm(titulo, texto, confirmar ? "Fechar mesmo assim" : "Fechar o mês", false, "Cancelar", true))) return;
    }
    await executarFechar(confirmar);
  };

  const { executar: executarReabrir, ocupado: reabrindo } = useAcaoUnicaDaTela(`${k}:reabrir`, async () => {
    setErro("");
    try {
      await apiEmpresa.call(apiEmpresa.client.POST("/contador/periodos/reabrir", { body: { competencia: mes, motivo } }));
      setMotivo("");
      setErro("");
      toast("Período reaberto.");
      await refazer();
    } catch (e) {
      setErro(msgErro(e, MSG_PADRAO_CONTADOR));
    }
  });

  const reabrir = async () => {
    if (!(await confirm("Reabrir o período?", "A empresa poderá fazer lançamentos neste mês novamente. Ela é avisada por e-mail, com o motivo.", "Reabrir", false, "Cancelar", celular))) return;
    await executarReabrir();
  };

  return { erro, avisos, motivo, setMotivo, pode, fechar, fechando, reabrir, reabrindo, node };
}
