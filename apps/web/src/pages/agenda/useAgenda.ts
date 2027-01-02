// O estado, as consultas e as gravações da Agenda: um só para as duas vistas. Fica no estado da tela, para sobreviver à troca de vista.
import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { useEffect } from "react";
import { dataCurta } from "../../lib/datas";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { ehNaoEncontrado, msgErroComPasso, msgErroSimples } from "../../lib/erro";
import { api, useCan, useMe } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { useToast } from "../../ui/ui";
import { CAMADAS, hojeISO, horaDe, instante, instanteMin, intervaloDaVisao, minutosDoDia, type Item, type Prefs, type VisaoTipo } from "./comum";
import { useRecarregarAgenda, type Rascunho } from "./Formulario";
import { useArrastar } from "./pecas";

export function useAgenda(equipe: boolean) {
  const can = useCan();
  const modo = useModoUI();
  const toast = useToast();
  const recarregar = useRecarregarAgenda();
  const hoje = hojeISO();
  // erro-silencioso: o erro é mostrado pelas duas vistas (Agenda.tsx e celular/AgendaCelular.tsx)
  const prefs = useQuery({ queryKey: ["agenda", "prefs"], queryFn: () => api.call(api.client.GET("/agenda/preferencias")), staleTime: 60_000 });
  const [visao, setVisao] = useEstadoDaTela<VisaoTipo | null>("agenda:visao", null);
  const v: VisaoTipo = visao ?? (modo === "celular" ? "dia" : ((prefs.data?.visao_padrao as VisaoTipo) ?? "semana"));
  const [ref0, setRef] = useEstadoDaTela("agenda:ref", hoje);
  const [ocultas, setOcultas] = useEstadoDaTela<string[] | null>("agenda:ocultas", null);
  const [pendentes] = useEstadoDaTela<{ current: string[] | null }>("agenda:pendentes", () => ({ current: null })); // camadas escolhidas antes de as preferências chegarem
  const ocultasAtuais = ocultas ?? prefs.data?.camadas_ocultas ?? [];
  const [pessoasSel, setPessoasSel] = useEstadoDaTela<string[]>("agenda:pessoas-sel", []);
  const [lojaSel, setLojaSel] = useEstadoDaTela("agenda:loja", "");
  const me = useMe().data;
  const [detalheId, setDetalheId] = useEstadoDaTela<string | null>("agenda:detalhe-id", () => new URLSearchParams(window.location.search).get("item"));
  const [detalhe, setDetalhe] = useEstadoDaTela<Item | null>("agenda:detalhe", null);
  const [form, setForm] = useEstadoDaTela<{ item: Item | null; rascunho?: Rascunho } | null>("agenda:form", null);
  const [filtros, setFiltros] = useEstadoDaTela("agenda:filtros", false);
  const [assinar, setAssinar] = useEstadoDaTela("agenda:assinar", false);
  const [google, setGoogle] = useEstadoDaTela<"google" | "microsoft" | null>("agenda:google", null);
  const [verMais, setVerMais] = useEstadoDaTela("agenda:ver-mais", 0);
  const [selecionado, setSelecionado] = useEstadoDaTela("agenda:selecionado", hoje);

  const base = intervaloDaVisao(v, ref0, verMais);
  const camadasPedidas = CAMADAS.map((c) => c.chave).filter((c) => !ocultasAtuais.includes(c)).join(",");
  const escopo = equipe ? "equipe" : "minhas";
  // erro-silencioso: o erro é mostrado pelas duas vistas (Agenda.tsx e celular/AgendaCelular.tsx)
  const dados = useQuery({
    queryKey: ["agenda", "visao", base.de, base.ate, escopo, camadasPedidas, pessoasSel.join(","), lojaSel],
    queryFn: () => api.call(api.client.GET("/agenda", { params: { query: { de: base.de, ate: base.ate, escopo, camadas: camadasPedidas || "meus", pessoas: pessoasSel.join(",") || undefined, loja_id: lojaSel || undefined } } })),
    placeholderData: keepPreviousData,
    refetchInterval: 60_000,
  });
  // erro-silencioso: o erro é mostrado pelas duas vistas (Agenda.tsx e celular/AgendaCelular.tsx)
  const pessoas = useQuery({ queryKey: ["agenda", "pessoas"], enabled: equipe && can("agenda.equipe.ver"), queryFn: () => api.call(api.client.GET("/agenda/pessoas")) });

  // CON-08/CRM-G14: volta da autorização do Google ou do Outlook (?conexao=ok|erro&mensagem=…&app=google_agenda|outlook_agenda): avisa, abre o painel do provedor e limpa o endereço
  useEffect(() => {
    const q = new URLSearchParams(window.location.search);
    const r = q.get("conexao");
    const app = q.get("app");
    if (!r || (app !== "google_agenda" && app !== "outlook_agenda")) return;
    toast(q.get("mensagem") || (r === "ok" ? "Conta conectada." : "Não foi possível conectar."), r === "ok" ? "ok" : "erro");
    setGoogle(app === "outlook_agenda" ? "microsoft" : "google");
    window.history.replaceState(null, "", window.location.pathname);
  }, []); // eslint-disable-line react-hooks/exhaustive-deps -- lê o retorno da conexão uma vez, na montagem

  // O link do sino abre o item: /agenda?item=ID
  useEffect(() => {
    if (!detalheId) return;
    // O aviso de uma série repetida traz também a ocorrência (?item=ID&ocorrencia=AAAA-MM-DD): abre a ocorrência, não a série.
    const oc = new URLSearchParams(window.location.search).get("ocorrencia");
    api.call(api.client.GET("/agenda/itens/{id}", { params: { path: { id: detalheId } } }))
      .then(async (it) => {
        if (oc && it.repetir) {
          const v = await api.call(api.client.GET("/agenda", { params: { query: { de: oc, ate: oc, camadas: "meus" } } })).catch((e) => { toast(msgErroComPasso(e, "Não foi possível abrir a ocorrência deste dia.", "Exibindo a série completa."), "erro"); return null; });
          it = v?.itens.find((x) => x.id === it.id && x.ocorrencia === oc) ?? it;
        }
        setDetalhe(it);
        setRef(it.dia);
      })
      // QUAL-40: só o 404 é «não encontrado»; rede ou 500 dizem que não foi possível abrir
      .catch((e) => toast(ehNaoEncontrado(e) ? "Item não encontrado." : msgErroSimples(e, "Não foi possível abrir o item."), "erro"))
      .finally(() => { setDetalheId(null); if (window.location.search) window.history.replaceState(null, "", window.location.pathname); });
  }, [detalheId]); // eslint-disable-line react-hooks/exhaustive-deps -- só quando chega um id novo pelo aviso

  const salvaPrefs = useMutation({
    mutationFn: (camadas_ocultas: string[]) => api.call(api.client.PUT("/agenda/preferencias", { body: { camadas_ocultas, visao_padrao: (prefs.data?.visao_padrao ?? "semana") as Prefs["visao_padrao"], lembrete_min: prefs.data?.lembrete_min ?? null, lembrete_email: prefs.data?.lembrete_email ?? false, resumo_email: prefs.data?.resumo_email ?? false, resumo_hora: prefs.data?.resumo_hora ?? undefined } })),
  });
  const alternar = (c: string) => {
    const novas = ocultasAtuais.includes(c) ? ocultasAtuais.filter((x) => x !== c) : [...ocultasAtuais, c];
    setOcultas(novas);
    // UX-44: sem ter lido as preferências, gravar mandaria o padrão por cima do que a pessoa tinha salvo.
    // A escolha feita antes de elas chegarem não se perde: fica guardada e é gravada quando chegam (efeito abaixo).
    if (equipe) return;
    if (prefs.data) salvaPrefs.mutate(novas.filter((x) => x !== "meus"));
    else pendentes.current = novas;
  };
  useEffect(() => {
    if (!prefs.data || !pendentes.current) return;
    salvaPrefs.mutate(pendentes.current.filter((x) => x !== "meus"));
    pendentes.current = null;
  }, [prefs.data]); // eslint-disable-line react-hooks/exhaustive-deps -- só quando as preferências chegam

  const itens = dados.data?.itens ?? [];
  const camadas = dados.data?.camadas ?? [];

  const reagenda = useMutation({
    mutationFn: ({ it, inicio }: { it: Item; inicio: string }) => api.call(api.client.PATCH("/agenda/itens/{id}", { params: { path: { id: it.id } }, body: { inicio, ...(it.repetir ? { escopo: "so_esta" as const, ocorrencia: it.ocorrencia } : {}) } })),
    onSuccess: (novo, { it }) => {
      recarregar();
      toast(`Reagendado para ${dataCurta(novo.dia)}${novo.dia_todo ? "" : " às " + horaDe(novo.inicio)}`, "ok", {
        rotulo: "Desfazer",
        aoTocar: () =>
          api.call(api.client.PATCH("/agenda/itens/{id}", { params: { path: { id: it.id } }, body: { inicio: it.inicio, fim: it.fim ?? undefined, ...(it.repetir ? { escopo: "so_esta" as const, ocorrencia: it.ocorrencia } : { sem_fim: !it.fim }) } })).then(recarregar).catch((e: Error) => toast(e.message, "erro")),
      });
    },
    onError: (e: Error) => toast(e.message || "Não foi possível reagendar.", "erro"),
  });
  const arrastar = useArrastar((it, alvo) => {
    const inicio = it.dia_todo ? instante(alvo.dia, "00:00") : instanteMin(alvo.dia, alvo.min ?? minutosDoDia(it.inicio));
    if (new Date(inicio).getTime() === new Date(it.inicio).getTime() || (alvo.dia === it.dia && alvo.min === undefined)) return;
    reagenda.mutate({ it, inicio });
  });
  const concluirRapido = useMutation({
    mutationFn: (it: Item) => api.call(api.client.POST("/agenda/itens/{id}/concluir", { params: { path: { id: it.id } }, body: { ocorrencia: it.ocorrencia || undefined } })),
    onSuccess: () => { recarregar(); toast("Tarefa concluída"); },
    onError: (e: Error) => toast(e.message || "Não foi possível concluir.", "erro"),
  });

  const novo = (rascunho?: Rascunho) => setForm({ item: null, rascunho });
  const alternarPessoa = (id: string) => setPessoasSel((s) => (s.includes(id) ? s.filter((x) => x !== id) : [...s, id]));

  // «Novo item» no botão do meio da barra do celular chega com `?novo=1`: tira o parâmetro e só então abre o formulário,
  // para o «voltar» do aparelho fechá-lo
  const nav = useNavigate();
  const pedidoNovo = useRouterState({ select: (s) => !equipe && !!(s.location.search as { novo?: unknown }).novo });
  const podeEditar = can("agenda.editar");
  useEffect(() => {
    if (!pedidoNovo) return;
    void nav({ to: "/agenda", search: {} as never, replace: true }).then(() => {
      if (podeEditar) novo({ dia: v === "mes" ? selecionado : ref0 });
    });
  }, [pedidoNovo, podeEditar]); // eslint-disable-line react-hooks/exhaustive-deps -- só quando chega o pedido

  return {
    can, modo, hoje, prefs, v, setVisao, ref0, setRef, ocultasAtuais, alternar, pessoasSel, setPessoasSel, lojaSel, setLojaSel, me,
    detalhe, setDetalhe, form, setForm, filtros, setFiltros, assinar, setAssinar, google, setGoogle, verMais, setVerMais,
    selecionado, setSelecionado, base, dados, pessoas,
    // a primeira carga falhou: as duas vistas dizem o erro em vez de mostrar a agenda vazia
    falhou: dados.isError && !dados.data,
    // sem conexão e sem a resposta deste período (o que está na tela seria o período anterior): nunca mostrar como vazio
    semConexao: dados.isPaused && (!dados.data || dados.isPlaceholderData),
    alternarPessoa, itens, camadas, arrastar, concluirRapido, novo,
  };
}

export type EstadoDaAgenda = ReturnType<typeof useAgenda>;
