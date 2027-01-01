import type { Schemas } from "@nitrous/api-client";
import { ApiError } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useEffect } from "react";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { useModoUI } from "../../shell/modo-ui";
import { api, useMe } from "../../lib/session";
import { NOMES_DIA_SEMANA, ORDEM_ISO, capitalizar, comFeira } from "../../lib/datas";
import { RAIZ_CAMADA, SELETOR_ERRO_COM_MENSAGEM, useIrParaErro } from "../../lib/ir-para-erro";
import { inteiroDoTexto } from "../../lib/format";
import { Field, Input, InputInteiro, Modal, Select, Switch, useToast } from "../../ui/ui";
import { useGoogleStatus } from "../../lib/google";
import { ErroApoio, ErroOpcoes } from "../../ui/ErroCarregar";
import { semRede, SemRede } from "./SemRede";
import "./relatorios.css";
import { temErrosDeCampo } from "../../lib/erro";

// REL-01: «Agendar envio». O mesmo formulário serve ao relatório fixo, ao personalizado salvo e ao Painel; quem roda e confere as
// permissões é a API (o envio sai com as permissões de quem agenda).
export type Agendamento = Schemas["RelAgendamento"];
type Entrada = Schemas["RelAgendamentoEntrada"];

/** O que está sendo agendado: vem da tela de onde o botão foi tocado. */
export type OrigemEnvio =
  | { tipo: "relatorio"; relatorioId: string; filtros: Record<string, string>; colunas: string[]; sort: string; ordem: string; temPeriodo: boolean }
  | { tipo: "personalizado"; personalizadoId: string }
  | { tipo: "painel"; layoutId?: string };

const CaixaCelular = lazy(() => import("./celular/CaixaCelular"));

export const chaveAgendados = ["relatorios", "agendados"] as const;

const PERIODOS = [
  { value: "mes_atual", label: "Mês atual" },
  { value: "mes_anterior", label: "Mês anterior" },
  { value: "ontem", label: "Ontem" },
  { value: "ultimos_7", label: "Últimos 7 dias" },
  { value: "ultimos_30", label: "Últimos 30 dias" },
  { value: "ano_atual", label: "Ano atual" },
  { value: "", label: "Datas fixas da tela" },
];
// value = dia ISO que a API guarda («1» = segunda … «7» = domingo).
const DIAS = ORDEM_ISO.map((d, i) => ({ value: String(i + 1), label: capitalizar(comFeira(NOMES_DIA_SEMANA[d])) }));
export const FORMATOS: Record<string, string> = { pdf: "PDF", xlsx: "Planilha (.xlsx)", csv: "CSV" };
export const FREQUENCIAS: Record<string, string> = { diario: "Todo dia", semanal: "Toda semana", mensal: "Todo mês" };

export function useOpcoesAgendamento(ativo: boolean) {
  return useQuery({ queryKey: [...chaveAgendados, "opcoes"], queryFn: () => api.call(api.client.GET("/relatorios-agendados/opcoes")), enabled: ativo, staleTime: 30_000 });
}

export function resumoFrequencia(a: Pick<Agendamento, "frequencia" | "hora" | "dia_semana" | "dia_mes">) {
  if (a.frequencia === "semanal") return `${DIAS.find((d) => d.value === String(a.dia_semana))?.label ?? "Semanal"} às ${a.hora}`;
  if (a.frequencia === "mensal") return `Todo dia ${a.dia_mes} às ${a.hora}`;
  return `Todo dia às ${a.hora}`;
}

export function AgendarEnvio({ aberto, onFechar, origem, nomeSugerido, existente }: { aberto: boolean; onFechar: () => void; origem: OrigemEnvio; nomeSugerido: string; existente?: Agendamento }) {
  const toast = useToast();
  const qc = useQueryClient();
  const opcoes = useOpcoesAgendamento(aberto);
  const relativo = origem.tipo === "painel" || (origem.tipo === "relatorio" && origem.temPeriodo);
  // o que se digitou fica no estado da tela: girar o aparelho troca a vista sem perder o formulário
  const k = "rel:agendar";
  const [nome, setNome] = useEstadoDaTela(`${k}:nome`, nomeSugerido);
  const [formato, setFormato] = useEstadoDaTela(`${k}:formato`, "pdf");
  const [freq, setFreq] = useEstadoDaTela(`${k}:freq`, "semanal");
  const [hora, setHora] = useEstadoDaTela(`${k}:hora`, "08:00");
  const [diaSemana, setDiaSemana] = useEstadoDaTela(`${k}:diaSemana`, "1");
  const [diaMes, setDiaMes] = useEstadoDaTela(`${k}:diaMes`, "1");
  const [periodo, setPeriodo] = useEstadoDaTela(`${k}:periodo`, "mes_atual");
  const [dest, setDest] = useEstadoDaTela<string[]>(`${k}:dest`, []);
  const [contador, setContador] = useEstadoDaTela(`${k}:contador`, false);
  const [erro, setErro] = useEstadoDaTela<Record<string, string>>(`${k}:erro`, {});
  const [aberturaDe, setAberturaDe] = useEstadoDaTela<string | null>(`${k}:abertura`, null);
  // a loja guardada deixou de valer (inativada ou sem acesso): a API recusa e a pessoa escolhe outra aqui mesmo
  const me = useMe();
  const [loja, setLoja] = useEstadoDaTela(`${k}:loja`, "");
  const [trocarLoja, setTrocarLoja] = useEstadoDaTela(`${k}:trocarLoja`, false);
  // CON-08: o mesmo envio também atualiza uma planilha na conta Google de quem agenda (só aparece para quem tem a conta Google ligada; com o Outlook, não)
  const google = useGoogleStatus(aberto);
  const planilhaAtual = useQuery({
    queryKey: [...chaveAgendados, "planilha-google", existente?.id],
    enabled: aberto && !!existente,
    queryFn: () => api.call(api.client.GET("/relatorios-agendados/{id}/planilha-google", { params: { path: { id: existente!.id } } })),
  });
  const [planilhaEscolhida, setPlanilha] = useEstadoDaTela<boolean | null>(`${k}:planilha`, null);
  const planilhaInicial = planilhaAtual.data?.ativo ?? false;
  const planilha = planilhaEscolhida ?? planilhaInicial;
  const googlePronto = google.data?.conectado === true && google.data.provedor === "google" && google.data.estado === "ativo" && (!existente || planilhaAtual.isSuccess);
  // UX-22d: os destinatários e o contador marcam só a mensagem (`small.err`) sob as caixas
  const irParaErro = useIrParaErro(SELETOR_ERRO_COM_MENSAGEM, RAIZ_CAMADA);

  // cada abertura recomeça do zero (ou do agendamento que está sendo editado)
  useEffect(() => {
    if (!aberto) return setAberturaDe(null);
    const abertura = `${existente?.id ?? "novo"}|${nomeSugerido}`;
    if (abertura === aberturaDe) return;
    setAberturaDe(abertura);
    setPlanilha(null);
    setErro({});
    setLoja("");
    setTrocarLoja(false);
    if (existente) {
      setNome(existente.nome);
      setFormato(existente.formato);
      setFreq(existente.frequencia);
      setHora(existente.hora);
      setDiaSemana(String(existente.dia_semana ?? 1));
      setDiaMes(String(existente.dia_mes ?? 1));
      setPeriodo(existente.periodo);
      setDest(existente.destinatarios.map((d) => d.id));
      setContador(existente.enviar_contador);
    } else {
      setNome(nomeSugerido);
      setFormato("pdf");
      setFreq("semanal");
      setHora("08:00");
      setDiaSemana("1");
      setDiaMes("1");
      setPeriodo("mes_atual");
      setDest([]);
      setContador(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- só uma abertura nova recomeça; a troca de vista não
  }, [aberto, existente, nomeSugerido]);

  const corpo = (): Entrada => {
    const base = { nome: nome.trim(), formato: formato as Entrada["formato"], frequencia: freq as Entrada["frequencia"], hora, destinatarios: dest, enviar_contador: contador } as Entrada;
    if (freq === "semanal") base.dia_semana = Number(diaSemana);
    if (freq === "mensal") base.dia_mes = Number(diaMes);
    if (origem.tipo === "relatorio") {
      // com período relativo, as datas da tela saem dos filtros: o envio calcula de e ate a cada rodada
      const filtros = { ...origem.filtros };
      if (loja) filtros.loja_id = loja;
      if (origem.temPeriodo && periodo) {
        delete filtros.de;
        delete filtros.ate;
      }
      return { ...base, origem: "relatorio", relatorio_id: origem.relatorioId, filtros, colunas: origem.colunas, sort: origem.sort, ordem: origem.ordem as Entrada["ordem"], periodo: origem.temPeriodo ? (periodo as Entrada["periodo"]) : "" };
    }
    if (origem.tipo === "personalizado") return { ...base, origem: "personalizado", personalizado_id: origem.personalizadoId };
    return { ...base, origem: "painel", layout_id: origem.layoutId, periodo: (periodo || "mes_atual") as Entrada["periodo"] };
  };

  // fechar de propósito descarta o formulário
  const fechar = () => {
    setAberturaDe(null);
    onFechar();
  };
  const salvar = useMutation({
    mutationFn: async () => {
      const body = corpo();
      let id = existente?.id;
      let semOrdenacao = false; // a API tira a ordenação por uma coluna que o perfil deixou de mostrar
      if (existente) {
        const salvo = await api.call(api.client.PUT("/relatorios-agendados/{id}", { params: { path: { id: existente.id } }, body }));
        semOrdenacao = !!body.sort && !salvo.sort;
      } else id = (await api.call(api.client.POST("/relatorios-agendados", { body }))).id;
      if (id && googlePronto && planilha !== planilhaInicial) {
        await api.call(api.client.PUT("/relatorios-agendados/{id}/planilha-google", { params: { path: { id } }, body: { ativo: planilha } }));
        qc.invalidateQueries({ queryKey: [...chaveAgendados, "planilha-google", id] });
      }
      return semOrdenacao;
    },
    onSuccess: (semOrdenacao) => {
      qc.invalidateQueries({ queryKey: chaveAgendados });
      toast(semOrdenacao ? "Agendamento atualizado. A ordenação por uma coluna que o seu perfil não exibe foi removida." : existente ? "Agendamento atualizado" : "Envio agendado");
      fechar();
    },
    onError: (e) => {
      if (e instanceof ApiError) {
        setErro(e.fields);
        if (origem.tipo === "relatorio" && e.fields["filtros.loja_id"]) setTrocarLoja(true);
        toast(temErrosDeCampo(e) ? "Confira os campos marcados." : e.message, "erro");
        if (temErrosDeCampo(e)) irParaErro();
      } else toast("Não foi possível agendar.", "erro");
    },
  });
  // girar o aparelho remonta a janela; o envio já pedido continua único
  const gravar = useAcaoUnicaDaTela("rel:agendar:salvar", async () => {
    // melhor-esforço: a falha já é avisada pelo `onError` da gravação
    await salvar.mutateAsync().catch(() => undefined);
  });
  const alternar = (id: string) => setDest((d) => (d.includes(id) ? d.filter((x) => x !== id) : [...d, id]));
  const semContador = !opcoes.data?.contador_email;
  // erros sem campo próprio na tela
  const comCampo = ["nome", "formato", "periodo", "frequencia", "dia_semana", "dia_mes", "hora", "destinatarios", "enviar_contador", ...(trocarLoja ? ["filtros.loja_id"] : [])];
  const outrosErros = Object.entries(erro).filter(([k]) => !comCampo.includes(k)).map(([, m]) => m);

  const celular = useModoUI() === "celular";
  const titulo = existente ? "Editar envio agendado" : "Agendar envio por e-mail";
  const rodape = (
        <>
          <button className="btn ghost" onClick={fechar}>
            Cancelar
          </button>
          <button className="btn primary" onClick={() => (setErro({}), void gravar.executar())} disabled={!nome.trim() || (dest.length === 0 && !contador) || gravar.ocupado} data-testid="agendar-salvar">
            {existente ? "Salvar" : "Agendar"}
          </button>
        </>
  );
  const miolo = (
      <div className="rel-agendar" data-testid="agendar-envio">
        <p className="rel-nota">O arquivo é gerado no momento do envio, para cada pessoa, com as permissões dela: quem não tiver acesso ao relatório não o recebe (o histórico registra) e custos são enviados apenas a quem pode vê-los. O contador nunca recebe custos.</p>
        <Field label="Nome do envio" req error={erro.nome}>
          <Input value={nome} onChange={(e) => setNome(e.target.value)} maxLength={80} data-testid="agendar-nome" />
        </Field>
        <div className="rel-agendar-grade">
          <Field label="Formato do arquivo" error={erro.formato}>
            <Select value={formato} onChange={(e) => setFormato(e.target.value)} options={Object.entries(FORMATOS).map(([value, label]) => ({ value, label }))} data-testid="agendar-formato" />
          </Field>
          {relativo && (
            <Field label="Período" error={erro.periodo} hint={periodo ? "Calculado a cada envio." : "Sempre as mesmas datas."}>
              <Select value={periodo} onChange={(e) => setPeriodo(e.target.value)} options={origem.tipo === "painel" ? PERIODOS.slice(0, -1) : PERIODOS} data-testid="agendar-periodo" />
            </Field>
          )}
          {trocarLoja && (
            <Field label="Loja" error={erro["filtros.loja_id"]}>
              <Select value={loja} onChange={(e) => setLoja(e.target.value)} placeholder="Selecione a loja" options={[{ value: "todas", label: "Todas as lojas" }, ...(me.data?.lojas ?? []).map((l) => ({ value: l.id, label: l.nome }))]} data-testid="agendar-loja" />
            </Field>
          )}
          <Field label="Periodicidade" error={erro.frequencia}>
            <Select value={freq} onChange={(e) => setFreq(e.target.value)} options={Object.entries(FREQUENCIAS).map(([value, label]) => ({ value, label }))} data-testid="agendar-frequencia" />
          </Field>
          {freq === "semanal" && (
            <Field label="Dia da semana" error={erro.dia_semana}>
              <Select value={diaSemana} onChange={(e) => setDiaSemana(e.target.value)} options={DIAS} data-testid="agendar-dia-semana" />
            </Field>
          )}
          {freq === "mensal" && (
            <Field label="Dia do mês" error={erro.dia_mes} hint="Em mês curto, aplica-se o último dia.">
              <InputInteiro min={1} max={31} value={inteiroDoTexto(diaMes)} onChange={(n) => setDiaMes(n === null ? "" : String(n))} data-testid="agendar-dia-mes" />
            </Field>
          )}
          <Field label="Hora (Brasília)" error={erro.hora}>
            <Input type="time" value={hora} onChange={(e) => setHora(e.target.value)} data-testid="agendar-hora" />
          </Field>
        </div>
        <fieldset className="rel-vis">
          <legend>Destinatários</legend>
          {semRede(opcoes) && <SemRede q={opcoes} />}
          {opcoes.isLoading && <small className="rel-nota" role="status">Carregando pessoas…</small>}
          {/* sem isto a falha parecia empresa sem ninguém para receber e contador sem e-mail (TD-ERRO-LISTAS-e) */}
          <ErroOpcoes q={opcoes} oque="as pessoas e o e-mail do contador" />
          <ErroApoio consultas={[[google, "a conta Google"], [planilhaAtual, "a planilha do Google"]]} />
          <div className="rel-vis-grupos rel-agendar-pessoas" data-testid="agendar-destinatarios">
            {(opcoes.data?.usuarios ?? []).map((u) => (
              <label key={u.id} className="rel-vis-op">
                <input type="checkbox" checked={dest.includes(u.id)} onChange={() => alternar(u.id)} data-testid={`agendar-dest-${u.email}`} />
                <span>
                  <b>{u.nome}</b>
                  <small>{u.email}</small>
                </span>
              </label>
            ))}
          </div>
          <label className="rel-vis-op" title={semContador ? "Cadastre o e-mail do contador em Fiscal › Pacote do contador." : undefined}>
            <input type="checkbox" checked={contador} disabled={semContador} onChange={(e) => setContador(e.target.checked)} data-testid="agendar-contador" />
            <span>
              <b>Contador</b>
              <small>{!opcoes.data ? "" : semContador ? "E-mail do contador não cadastrado (Fiscal › Pacote do contador)." : opcoes.data.contador_email}</small>
            </span>
          </label>
          {googlePronto && (
            <div className="rel-vis-op" data-testid="agendar-planilha-google">
              <span>
                <b>Atualizar uma planilha do Google</b>
                <small>A cada envio, os dados também são registrados em uma planilha «Nitrous» na sua conta Google ({google.data?.conta}).</small>
              </span>
              <Switch checked={planilha} onChange={setPlanilha} label="Atualizar uma planilha do Google" />
            </div>
          )}
          {erro.destinatarios && <small className="err">{erro.destinatarios}</small>}
          {erro.enviar_contador && <small className="err">{erro.enviar_contador}</small>}
        </fieldset>
        {outrosErros.length > 0 && <small className="err">{outrosErros.join(" ")}</small>}
      </div>
  );
  if (celular)
    return aberto ? (
      <Suspense fallback={null}>
        <CaixaCelular aberta titulo={titulo} onFechar={fechar} rodape={rodape}>
          {miolo}
        </CaixaCelular>
      </Suspense>
    ) : null;
  return (
    <Modal open={aberto} onClose={fechar} title={titulo} footer={rodape}>
      {miolo}
    </Modal>
  );
}
