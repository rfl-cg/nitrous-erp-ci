// Regras compartilhadas do Pacote do contador (CEL-15B): Gerar, Envio automático e Histórico.
import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo } from "react";
import { capitalizar, listaMeses, mesAno } from "../../lib/datas";
import { msgErroSimples, temErrosDeCampo } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { numeroAte } from "../../lib/numeros";
import { api, useCan, useMe } from "../../lib/session";
import { emailValido } from "../../lib/validacao";
import { useModoUI } from "../../shell/modo-ui";
import { useConfirm, useToast } from "../../ui/ui";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";

export type Pacote = Schemas["Pacote"];
export type Conteudo = Schemas["Conteudo"];
export type Contagem = Schemas["Contagem"];
export type AbaPacote = "gerar" | "auto" | "hist";

export const TUDO_PACOTE: Conteudo = { nfe: true, nfce: true, nfse: true, recebidas: true, resumo_pdf: true, resumo_csv: true };
export const MSG_EMAIL_PACOTE = "Informe um e-mail completo, como nome@empresa.com.br.";

export const nomeMesPacote = (ym: string) => {
  const [a, m] = ym.split("-").map(Number);
  return capitalizar(mesAno(a, m - 1));
};

export const mesAnteriorPacote = () => listaMeses(13)[1];
export const milharPacote = (n: number) => numeroAte(n, 3);
export const dataLongaPacote = (iso: string) => {
  const [a, m, d] = iso.split("-").map(Number);
  return `${d} de ${mesAno(a, m - 1)}`;
};

export function usePacoteGerar(irHistorico: () => void) {
  const toast = useToast();
  const modo = useModoUI();
  const { confirm, node: nodeConfirm } = useConfirm();
  const { baixar, baixando } = useBaixarArquivo();
  const qc = useQueryClient();
  const me = useMe().data;

  const [mes, setMes] = useEstadoDaTela("pacote-gerar:mes", mesAnteriorPacote);
  const [lojasTodas, setLojasTodas] = useEstadoDaTela<Schemas["LojaPacote"][]>("pacote-gerar:lojas-todas", []);
  const [sel, setSel] = useEstadoDaTela<string[] | null>("pacote-gerar:sel", null);
  const [c, setC] = useEstadoDaTela<Conteudo>("pacote-gerar:conteudo", TUDO_PACOTE);
  const [passo, setPasso] = useEstadoDaTela<"form" | "email">("pacote-gerar:passo", "form");
  const [para, setPara] = useEstadoDaTela("pacote-gerar:para", "");
  const [copia, setCopia] = useEstadoDaTela("pacote-gerar:copia", true);
  const [erroPara, setErroPara] = useEstadoDaTela("pacote-gerar:erro-para", "");
  const [pedido, setPedido] = useEstadoDaTela<{ id: string; email: boolean } | null>("pacote-gerar:pedido", null);
  const [pronto, setPronto] = useEstadoDaTela<Pacote | null>("pacote-gerar:pronto", null);

  const lojasPedidas = sel && sel.length < lojasTodas.length ? sel : undefined;
  // erro-silencioso: quem usa o hook trata a falha com ErroCarregar/AvisoAtualizar
  const contagem = useQuery({
    queryKey: ["pacote-contagem", mes, lojasPedidas ?? "todas", c],
    queryFn: () =>
      api.call(
        api.client.GET("/fiscal/pacote-contador/contagem", {
          params: { query: { mes, loja_ids: lojasPedidas, nfe: c.nfe, nfce: c.nfce, nfse: c.nfse, recebidas: c.recebidas, resumo_pdf: c.resumo_pdf, resumo_csv: c.resumo_csv } },
        }),
      ),
    enabled: sel === null || sel.length > 0,
    placeholderData: (anterior) => anterior,
  });
  const k: Contagem | undefined = contagem.data;

  useEffect(() => {
    if (k && lojasTodas.length === 0 && k.todas_lojas) {
      setLojasTodas(k.lojas);
      setSel(k.lojas.map((l) => l.id));
    }
    if (k?.email_contador && !para) setPara(k.email_contador);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- preenche só quando chega a configuração; não sobrescreve o que a pessoa escolheu
  }, [k]);

  // erro-silencioso: acompanha a geração; a tela mostra o estado da geração
  const acompanha = useQuery({
    queryKey: ["pacote", pedido?.id],
    queryFn: () => api.call(api.client.GET("/fiscal/pacote-contador/{id}", { params: { path: { id: pedido!.id } } })),
    enabled: !!pedido,
    refetchInterval: (q) => (q.state.data && q.state.data.status === "gerando" ? 700 : q.state.data?.email_para && !q.state.data.envio_status && q.state.data.status === "pronto" ? 700 : false),
  });
  const p = acompanha.data;

  const baixarPacote = (x: Pacote) =>
    baixar(`/fiscal/pacote-contador/${x.id}/arquivo`, { nomeArquivo: (sugerido) => sugerido || x.nome_arquivo, sucesso: `Pacote pronto: ${x.nome_arquivo}`, falha: "Não foi possível baixar o pacote." });

  useEffect(() => {
    if (!p || !pedido || pronto) return;
    if (p.status === "falhou") {
      toast(p.erro || "Não foi possível gerar o pacote.", "erro");
      setPedido(null);
    } else if (p.status === "pronto" && pedido.email) {
      if (p.envio_status === "enviado") {
        toast(`Pacote de ${p.mes_nome.toLowerCase()} enviado para ${p.email_para}`);
        void qc.invalidateQueries({ queryKey: ["pacotes-contador"] });
        setPedido(null);
        setPasso("form");
        irHistorico();
      } else if (p.envio_status === "falhou") {
        toast(p.envio_erro || "O e-mail não foi enviado.", "erro");
        setPedido(null);
        irHistorico();
      }
    } else if (p.status === "pronto" && !pedido.email) {
      setPronto(p);
      void baixarPacote(p);
      void qc.invalidateQueries({ queryKey: ["pacotes-contador"] });
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reage só ao pacote novo do acompanhamento
  }, [p]);

  const { executar: executarIniciar, ocupado: enviando } = useAcaoUnicaDaTela("pacote-gerar:iniciar", async (email: boolean) => {
    setErroPara("");
    try {
      const r = await api.call(
        api.client.POST("/fiscal/pacote-contador", {
          body: { mes, loja_ids: lojasPedidas, conteudo: c, enviar_para: email ? para.trim() : undefined, copia_para: email && copia && me?.email ? me.email : undefined },
        }),
      );
      setPronto(null);
      setPedido({ id: r.id, email });
    } catch (e) {
      if (e instanceof ApiError && e.fields.enviar_para) setErroPara(e.fields.enviar_para);
      else toast(msgErroSimples(e, "Não foi possível gerar o pacote."), "erro");
    }
  });

  const iniciar = async (email: boolean) => {
    if (email && !emailValido(para)) {
      setErroPara(MSG_EMAIL_PACOTE);
      return;
    }
    if (email && modo === "celular") {
      const ok = await confirm(`Enviar o pacote para ${para.trim()}?`, `Será gerado e enviado por e-mail o pacote de ${nomeMesPacote(mes).toLowerCase()}.`, "Enviar e-mail", false, "Cancelar", true);
      if (!ok) return;
    }
    await executarIniciar(email);
  };

  const gerando = !!pedido && !pronto && p?.status !== "falhou";
  const todasMarcadas = sel !== null && sel.length === lojasTodas.length;
  const semNada = !c.nfe && !c.nfce && !c.nfse && !c.recebidas;
  const vazio = !!k && k.total_xml + k.total_eventos === 0;
  const travado = vazio || contagem.isLoading || gerando || (sel !== null && sel.length === 0) || (semNada && !c.resumo_csv && !c.resumo_pdf);
  const alterarLoja = (id: string, on: boolean) => setSel((s) => (on ? [...(s ?? []), id] : (s ?? []).filter((x) => x !== id)));

  return {
    me, mes, setMes, lojasTodas, sel, setSel, c, setC, passo, setPasso, para, setPara, copia, setCopia, erroPara, setErroPara,
    pedido, setPedido, pronto, setPronto, lojasPedidas, contagem, k, acompanha, p, enviando, baixando,
    gerando, todasMarcadas, vazio, travado, alterarLoja, baixarPacote, iniciar, nodeConfirm,
  };
}

export type FormAutoPacote = { ativo: boolean; dia: number; email: string; copia: boolean; copiaTocada?: boolean; lojas: string[] | null; c: Conteudo };

export function usePacoteAutomatico() {
  const toast = useToast();
  const qc = useQueryClient();
  const me = useMe().data;
  // erro-silencioso: quem usa o hook trata a falha com ErroCarregar/ErroOpcoes
  const cfg = useQuery({ queryKey: ["pacote-config"], queryFn: () => api.call(api.client.GET("/fiscal/pacote-contador/config")) });
  // erro-silencioso: quem usa o hook trata a falha com ErroOpcoes
  const lojas = useQuery({ queryKey: ["pacote-lojas"], queryFn: () => api.call(api.client.GET("/fiscal/pacote-contador/contagem", { params: { query: { mes: mesAnteriorPacote() } } })) });
  const [f, setF] = useEstadoDaTela<FormAutoPacote | null>("pacote-auto:f", null);
  const [base, setBase] = useEstadoDaTela("pacote-auto:base", "");
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>("pacote-auto:erros", {});
  const [conteudoAberto, setConteudoAberto] = useEstadoDaTela("pacote-auto:conteudo", false);

  const d = cfg.data;
  useEffect(() => {
    if (d && !f) {
      const ini: FormAutoPacote = { ativo: d.ativo, dia: d.dia, email: d.email, copia: !!d.copia_para, lojas: d.loja_ids.length ? d.loja_ids : null, c: d.conteudo };
      setF(ini);
      setBase(JSON.stringify(ini));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- preenche só quando chega o agendamento
  }, [d]);

  const todas = lojas.data?.lojas ?? [];
  const resumoConteudo = useMemo(() => {
    if (!f) return "";
    const tipos = [f.c.nfe && "NF-e", f.c.nfce && "NFC-e", f.c.nfse && "NFS-e"].filter(Boolean).join(", ");
    return `${tipos || "Nenhuma nota emitida"}${f.c.recebidas ? " e NF-e recebidas" : ""}, com eventos`;
  }, [f]);

  const { executar: salvar, ocupado: salvando } = useAcaoUnicaDaTela("pacote-auto:salvar", async () => {
    if (!f) return;
    const e: Record<string, string> = {};
    if (f.ativo && !emailValido(f.email)) e.email = MSG_EMAIL_PACOTE;
    setErros(e);
    if (Object.keys(e).length) return;
    const minhas = f.lojas?.filter((l) => todas.some((x) => x.id === l));
    try {
      const r = await api.call(
        api.client.PUT("/fiscal/pacote-contador/config", {
          body: {
            ativo: f.ativo,
            dia: f.dia,
            email: f.email.trim(),
            copia_para: !f.copiaTocada ? (d?.copia_para ?? "") : f.copia && me?.email ? me.email : "",
            loja_ids: minhas && (minhas.length < todas.length || (minhas.length > 0 && minhas.length < (f.lojas?.length ?? 0))) ? minhas : [],
            conteudo: f.c,
          },
        }),
      );
      qc.setQueryData(["pacote-config"], r);
      const salvo: FormAutoPacote = { ativo: r.ativo, dia: r.dia, email: r.email, copia: !!r.copia_para, lojas: r.loja_ids.length ? r.loja_ids : null, c: r.conteudo };
      setF(salvo);
      setBase(JSON.stringify(salvo));
      toast(r.ativo && r.proximo_envio ? `Envio automático salvo. Próximo: ${dataLongaPacote(r.proximo_envio.data)}.` : "Envio automático desativado.");
    } catch (x) {
      if (x instanceof ApiError && temErrosDeCampo(x)) setErros(x.fields);
      else toast(msgErroSimples(x, "Não foi possível salvar."), "erro");
    }
  });

  const limparRascunho = () => {
    setF(null);
    setErros({});
    setBase("");
  };
  const sujo = !!f && base !== "" && JSON.stringify(f) !== base;

  return { me, cfg, lojas, d, f, setF, erros, salvando, conteudoAberto, setConteudoAberto, todas, resumoConteudo, salvar, sujo, limparRascunho };
}

export function usePacoteHistorico() {
  const toast = useToast();
  const modo = useModoUI();
  const { confirm, node: nodeConfirm } = useConfirm();
  const { baixar, baixando } = useBaixarArquivo();
  const qc = useQueryClient();
  const [ocupadoId, setOcupadoId] = useEstadoDaTela<string | null>("pacote-hist:ocupado", null);
  const [linkDe, setLinkDe] = useEstadoDaTela<Pacote | null>("pacote-hist:link", null);
  const podeLink = useCan()("fiscal.pacote_contador");
  // erro-silencioso: quem usa o hook trata a falha com estadoDaLista + ErroCarregar
  const lista = useQuery({
    queryKey: ["pacotes-contador"],
    queryFn: () => api.call(api.client.GET("/fiscal/pacote-contador")),
    refetchInterval: (q) => (q.state.data?.some((x) => x.status === "gerando") ? 1500 : false),
  });

  const { executar: executarReenviar } = useAcaoUnicaDaTela("pacote-hist:reenviar", async (x: Pacote) => {
    setOcupadoId(x.id);
    try {
      await api.call(api.client.POST("/fiscal/pacote-contador/{id}/reenviar", { params: { path: { id: x.id } } }));
      toast(`Pacote reenviado para ${x.email_para}`);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível reenviar."), "erro");
    } finally {
      setOcupadoId(null);
      void qc.invalidateQueries({ queryKey: ["pacotes-contador"] });
    }
  });

  const reenviar = async (x: Pacote) => {
    if (modo === "celular") {
      const ok = await confirm(`Reenviar o pacote de ${x.mes_nome}?`, `O e-mail será reenviado para ${x.email_para}.`, "Reenviar", false, "Cancelar", true);
      if (!ok) return;
    }
    await executarReenviar(x);
  };

  const baixarPacote = (x: Pacote) =>
    baixar(`/fiscal/pacote-contador/${x.id}/arquivo`, { nomeArquivo: (sugerido) => sugerido || x.nome_arquivo, falha: "Não foi possível baixar o pacote." });

  return { lista, falhou: lista.isError, itens: lista.data ?? [], ocupadoId, linkDe, setLinkDe, podeLink, baixando, reenviar, baixarPacote, nodeConfirm };
}
