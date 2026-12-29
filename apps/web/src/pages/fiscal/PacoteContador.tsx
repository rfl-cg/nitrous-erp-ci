import { msgErroSimples, temErrosDeCampo } from "../../lib/erro";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { ArrowsClockwise, CalendarBlank, CheckCircle, ClockCounterClockwise, DownloadSimple, Envelope, FileArchive, FileX, Info, LinkSimple, PaperPlaneTilt, Warning } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useMemo, useState } from "react";
import { dataHoraBR, plural } from "../../lib/format";
import { capitalizar, listaMeses, mesAno } from "../../lib/datas.ts";
import { api, useCan, useMe } from "../../lib/session";
import { lerSuporte } from "../../lib/suporte";
import { Button, Field, Input, Modal, Motivo, Select, Spinner, Switch, Tabs, useToast, ThAcoes } from "../../ui/ui";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import "./fiscal.css";
import { numeroAte, tamanhoArquivo } from "../../lib/numeros";
import { emailValido } from "../../lib/validacao";
import { LinkPublico } from "../../ui/LinkPublico";

type Pacote = Schemas["Pacote"];
type Conteudo = Schemas["Conteudo"];
type Contagem = Schemas["Contagem"];
type Aba = "gerar" | "auto" | "hist";

const TUDO: Conteudo = { nfe: true, nfce: true, nfse: true, recebidas: true, resumo_pdf: true, resumo_csv: true };
const nomeMes = (ym: string) => {
  const [a, m] = ym.split("-").map(Number);
  return capitalizar(mesAno(a, m - 1));
};
/** Os últimos 13 meses (o atual e 12 para trás), do mais novo ao mais antigo. */
const mesAnterior = () => listaMeses(13)[1];
const milhar = (n: number) => numeroAte(n, 3);
const MSG_EMAIL = "Informe um e-mail completo, como nome@empresa.com.br.";

function SeloSituacao({ p }: { p: Pacote }) {
  const m: Record<string, [string, string]> = { gerando: ["Gerando", "azul"], pronto: ["Pronto", "cinza"], baixado: ["Baixado", "cinza"], enviado: ["Enviado", "verde"], falhou: ["Falhou", "vermelho"] };
  const [nome, cor] = m[p.situacao] ?? [p.situacao, "cinza"];
  return <span className={`status sit-${cor}`}>{nome}</span>;
}

export default function PacoteContador({ onClose, aba: abaInicial = "gerar" }: { onClose: () => void; aba?: Aba }) {
  const [aba, setAba] = useState<Aba>(abaInicial);
  return (
    <Modal open onClose={onClose} title="Pacote do contador" wide footer={null}>
      <div className="pc">
        <Tabs<Aba>
          value={aba}
          onChange={setAba}
          items={[
            { value: "gerar", label: "Gerar pacote" },
            { value: "auto", label: "Envio automático" },
            { value: "hist", label: "Histórico" },
          ]}
        />
        {aba === "gerar" && <Gerar irHistorico={() => setAba("hist")} />}
        {aba === "auto" && <Automatico />}
        {aba === "hist" && <Historico irGerar={() => setAba("gerar")} />}
      </div>
    </Modal>
  );
}

// ---------- Gerar ----------

function Gerar({ irHistorico }: { irHistorico: () => void }) {
  const toast = useToast();
  const { baixar, baixando } = useBaixarArquivo();
  const qc = useQueryClient();
  const me = useMe().data;
  const [mes, setMes] = useState(mesAnterior);
  const [lojasTodas, setLojasTodas] = useState<Schemas["LojaPacote"][]>([]);
  const [sel, setSel] = useState<string[] | null>(null); // null = todas
  const [c, setC] = useState<Conteudo>(TUDO);
  const [passo, setPasso] = useState<"form" | "email">("form");
  const [para, setPara] = useState("");
  const [copia, setCopia] = useState(true);
  const [erroPara, setErroPara] = useState("");
  const [pedido, setPedido] = useState<{ id: string; email: boolean } | null>(null);
  const [pronto, setPronto] = useState<Pacote | null>(null);
  const [enviando, setEnviando] = useState(false);

  const lojasPedidas = sel && sel.length < lojasTodas.length ? sel : undefined;
  const contagem = useQuery({
    queryKey: ["pacote-contagem", mes, lojasPedidas ?? "todas", c],
    queryFn: () => api.call(api.client.GET("/fiscal/pacote-contador/contagem", { params: { query: { mes, loja_ids: lojasPedidas, nfe: c.nfe, nfce: c.nfce, nfse: c.nfse, recebidas: c.recebidas, resumo_pdf: c.resumo_pdf, resumo_csv: c.resumo_csv } } })),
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
  }, [k]); // eslint-disable-line react-hooks/exhaustive-deps -- preenche só quando chega a configuração; não sobrescreve o que a pessoa escolheu

  const acompanha = useQuery({
    queryKey: ["pacote", pedido?.id],
    queryFn: () => api.call(api.client.GET("/fiscal/pacote-contador/{id}", { params: { path: { id: pedido!.id } } })),
    enabled: !!pedido,
    refetchInterval: (q) => (q.state.data && q.state.data.status === "gerando" ? 700 : q.state.data?.email_para && !q.state.data.envio_status && q.state.data.status === "pronto" ? 700 : false),
  });
  const p = acompanha.data;
  useEffect(() => {
    if (!p || !pedido || pronto) return;
    if (p.status === "falhou") {
      toast(p.erro || "Não foi possível gerar o pacote.", "erro");
      setPedido(null);
    } else if (p.status === "pronto" && pedido.email) {
      if (p.envio_status === "enviado") {
        toast(`Pacote de ${p.mes_nome.toLowerCase()} enviado para ${p.email_para}`);
        void qc.invalidateQueries({ queryKey: ["pacotes-contador"] });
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
  }, [p]); // eslint-disable-line react-hooks/exhaustive-deps -- reage só ao pacote novo do acompanhamento; baixar e o toast não podem repetir

  const baixarPacote = (x: Pacote) =>
    baixar(`/fiscal/pacote-contador/${x.id}/arquivo`, { nomeArquivo: (sugerido) => sugerido || x.nome_arquivo, sucesso: `Pacote pronto: ${x.nome_arquivo}`, falha: "Não foi possível baixar o pacote." });

  const iniciar = async (email: boolean) => {
    if (email && !emailValido(para)) return setErroPara(MSG_EMAIL);
    setErroPara("");
    setEnviando(true);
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
    } finally {
      setEnviando(false);
    }
  };

  const gerando = !!pedido && !pronto && p?.status !== "falhou";
  const todasMarcadas = sel !== null && sel.length === lojasTodas.length;
  const semNada = !c.nfe && !c.nfce && !c.nfse && !c.recebidas;
  const vazio = !!k && k.total_xml + k.total_eventos === 0;
  const travado = vazio || contagem.isLoading || gerando || (sel !== null && sel.length === 0) || (semNada && !c.resumo_csv && !c.resumo_pdf);
  const alterarLoja = (id: string, on: boolean) => setSel((s) => (on ? [...(s ?? []), id] : (s ?? []).filter((x) => x !== id)));
  const qtd = (v?: number) => (contagem.isLoading || (v === undefined && !contagem.isError) ? <span className="sk" style={{ width: 56, height: 12 }} aria-hidden /> : v === undefined ? <span className="pc-qtd">—</span> : <span className="pc-qtd"><b>{milhar(v)}</b> XML</span>);

  if (passo === "email") {
    const semEmail = k && !k.email_disponivel;
    return (
      <>
        <div className="fis-total pc-total" data-testid="pacote-resumo-email">
          <FileArchive className="ic" />
          <div style={{ flex: 1 }}>
            <b>
              {nomeMes(mes)} · {lojasPedidas ? `${lojasPedidas.length} ${plural(lojasPedidas.length, "loja", "lojas")}` : "todas as lojas"} · {milhar(k?.total_xml ?? 0)} XML
            </b>
            <small>ZIP de cerca de {tamanhoArquivo(k?.bytes_estimados ?? 0)}, com o resumo em PDF e CSV</small>
          </div>
        </div>
        <Field label="E-mail do contador" error={erroPara} hint="Fica salvo para os próximos envios.">
          <Input kind="email" type="email" inputMode="email" autoComplete="email" value={para} onChange={(e) => setPara(e.target.value)} aria-label="E-mail do contador" data-testid="pacote-email-para" />
        </Field>
        {me?.email && (
          <label className="pc-ck">
            <input type="checkbox" checked={copia} onChange={(e) => setCopia(e.target.checked)} />
            Enviar uma cópia para mim ({me.email})
          </label>
        )}
        {semEmail ? (
          <div className="alert pc-alerta" role="alert" data-testid="pacote-sem-email">
            <Warning className="ic" />
            <div>
              <b>O envio de e-mails não está configurado.</b> Configure em <Link to="/configuracoes/emails">Configurações › E-mails</Link>. Até lá, é possível baixar o ZIP e enviá-lo por conta própria.
            </div>
          </div>
        ) : (
          <p className="pc-nota">Acima de 20 MB, o e-mail leva um link para baixar, com a validade dos links do pacote (padrão 90 dias), em vez do anexo.</p>
        )}
        <div className="pc-foot">
          <button className="btn ghost" onClick={() => setPasso("form")} disabled={gerando}>
            Voltar
          </button>
          <span style={{ flex: 1 }} />
          {semEmail && (
            <button className="btn" onClick={() => (setPasso("form"), void iniciar(false))}>
              <DownloadSimple className="ic" />
              Baixar ZIP
            </button>
          )}
          <Button className="btn primary" carregando={enviando || gerando} disabled={!!semEmail} title={semEmail ? "Configure o envio de e-mails" : undefined} aria-describedby={semEmail ? "pacote-enviar-motivo" : undefined} onClick={() => iniciar(true)} data-testid="pacote-enviar">
            <PaperPlaneTilt className="ic" />
            Enviar
          </Button>
          {semEmail && <Motivo id="pacote-enviar-motivo">Configure o envio de e-mails</Motivo>}
        </div>
        {gerando && <Progresso p={p} />}
        {gerando && <ErroOpcoes q={acompanha} oque="o andamento do pacote" />}
      </>
    );
  }

  return (
    <>
      <div className="pc-grid">
        <Field label="Mês" hint="Pela data de emissão (e de entrada, nas recebidas).">
          <Select value={mes} onChange={(e) => setMes(e.target.value)} options={listaMeses(13).map((m) => ({ value: m, label: nomeMes(m) }))} aria-label="Mês" data-testid="pacote-mes" disabled={gerando} />
        </Field>
        <fieldset className="pc-fs" disabled={gerando}>
          <legend>Lojas</legend>
          <label className="pc-ck">
            <input type="checkbox" checked={todasMarcadas} onChange={(e) => setSel(e.target.checked ? lojasTodas.map((l) => l.id) : [])} data-testid="pacote-todas-lojas" />
            <span>Todas as lojas</span>
          </label>
          {lojasTodas.map((l) => (
            <label key={l.id} className="pc-ck">
              <input type="checkbox" checked={sel?.includes(l.id) ?? false} onChange={(e) => alterarLoja(l.id, e.target.checked)} />
              <span>
                {l.nome}
                {l.cnpj && <small>{l.cnpj}</small>}
              </span>
            </label>
          ))}
          {lojasTodas.length === 0 && <span className="sk" style={{ width: 120, height: 12 }} aria-hidden />}
        </fieldset>
      </div>
      <fieldset className="pc-fs" disabled={gerando}>
        <legend>Conteúdo do pacote</legend>
        {(
          [
            ["nfe", "NF-e emitidas", k?.nfe],
            ["nfce", "NFC-e emitidas", k?.nfce],
            ["nfse", "NFS-e emitidas", k?.nfse],
            ["recebidas", "NF-e recebidas (compras)", k?.recebidas],
          ] as const
        ).map(([chave, rotulo, n]) => (
          <label key={chave} className="pc-ck pc-linha">
            <input type="checkbox" checked={c[chave]} onChange={(e) => setC({ ...c, [chave]: e.target.checked })} data-testid={`pacote-inclui-${chave}`} />
            <span>{rotulo}</span>
            {qtd(n)}
          </label>
        ))}
        <div className="pc-nota">Cancelamentos, cartas de correção e inutilizações são incluídos, com os XML dos eventos.</div>
        <label className="pc-ck">
          <input type="checkbox" checked={c.resumo_pdf} onChange={(e) => setC({ ...c, resumo_pdf: e.target.checked })} />
          <span>Resumo do mês em PDF</span>
        </label>
        <label className="pc-ck">
          <input type="checkbox" checked={c.resumo_csv} onChange={(e) => setC({ ...c, resumo_csv: e.target.checked })} />
          <span>Resumo do mês em CSV</span>
        </label>
      </fieldset>

      {estadoDaLista(contagem, false) === "erro" && <ErroCarregar q={contagem} oque="a contagem das notas" />}
      {vazio ? (
        <div className="pc-vazio" data-testid="pacote-vazio">
          <FileX className="ic lg" />
          <b>Nenhuma nota em {nomeMes(mes).toLowerCase()} nas lojas selecionadas</b>
          <p>{mes === listaMeses(13)[0] ? "O mês ainda está em andamento. Selecione outro mês ou outras lojas." : "Selecione outro mês ou outras lojas."}</p>
        </div>
      ) : (
        k && (
          <div className="fis-total pc-total" data-testid="pacote-total">
            <FileArchive className="ic" />
            <div style={{ flex: 1 }}>
              <b>
                {milhar(k.total_xml)} XML de notas · {milhar(k.total_eventos)} evento{k.total_eventos === 1 ? "" : "s"}
              </b>
              <small>ZIP de cerca de {tamanhoArquivo(k.bytes_estimados)}{c.resumo_pdf || c.resumo_csv ? `, com o resumo em ${[c.resumo_pdf && "PDF", c.resumo_csv && "CSV"].filter(Boolean).join(" e ")}` : ""}</small>
            </div>
          </div>
        )
      )}
      {k && k.em_digitacao > 0 && (
        <div className="alert pc-alerta aviso" data-testid="pacote-aviso-digitacao">
          <Warning className="ic" />
          <div>
            <b>
              {k.em_digitacao} nota{k.em_digitacao === 1 ? "" : "s"} de {nomeMes(mes).split(" ")[0].toLowerCase()} {k.em_digitacao === 1 ? "está" : "estão"} em digitação
            </b>{" "}
            e não {k.em_digitacao === 1 ? "entra" : "entram"} no pacote. Emita ou exclua antes, se o contador precisar delas.
          </div>
        </div>
      )}
      {k && k.fora_producao > 0 && (
        <div className="alert pc-alerta info" data-testid="pacote-aviso-teste">
          <Info className="ic" />
          <div>
            {k.fora_producao} nota{k.fora_producao === 1 ? "" : "s"} de homologação ou de teste (sem valor fiscal) não são incluídas no pacote.
          </div>
        </div>
      )}
      {k && k.so_resumo > 0 && (
        <div className="alert pc-alerta info" data-testid="pacote-aviso-resumo">
          <Info className="ic" />
          <div>
            {k.so_resumo} nota{k.so_resumo === 1 ? "" : "s"} recebida{k.so_resumo === 1 ? "" : "s"} só {k.so_resumo === 1 ? "tem" : "têm"} o resumo da SEFAZ, sem o XML completo, e não são incluídas. Registre a ciência da operação para baixar o XML.
          </div>
        </div>
      )}

      {gerando && <Progresso p={p} />}
      {gerando && <ErroOpcoes q={acompanha} oque="o andamento do pacote" />}
      {pronto && (
        <div className="pc-pronto" data-testid="pacote-pronto">
          <CheckCircle className="ic lg" weight="fill" />
          <div className="nm">
            <b>{pronto.nome_arquivo}</b>
            <small className="num">
              {tamanhoArquivo(pronto.bytes)} · {milhar(pronto.qtd_xml)} XML · {milhar(pronto.qtd_eventos)} eventos
            </small>
          </div>
          <button className="btn" onClick={() => baixarPacote(pronto)} disabled={baixando}>
            <DownloadSimple className="ic" />
            Baixar novamente
          </button>
        </div>
      )}

      <div className="pc-foot">
        <button className="btn" disabled={travado} onClick={() => setPasso("email")} data-testid="pacote-ir-email">
          <Envelope className="ic" />
          Enviar por e-mail
        </button>
        <span style={{ flex: 1 }} />
        <Button className="btn primary" disabled={travado} carregando={enviando || gerando} onClick={() => (pronto ? (setPronto(null), setPedido(null)) : iniciar(false))} data-testid="pacote-baixar">
          <DownloadSimple className="ic" />
          {pronto ? "Gerar outro" : "Baixar ZIP"}
        </Button>
      </div>
    </>
  );
}

function Progresso({ p }: { p?: Pacote }) {
  const total = p?.total ?? 0;
  const frac = total > 0 ? Math.min(1, (p?.progresso ?? 0) / total) : 0;
  return (
    <div className="pc-prog" role="status" aria-live="polite" data-testid="pacote-progresso">
      <div className="l">
        <b>Reunindo os XML…</b>
        <span className="num">
          {milhar(p?.progresso ?? 0)} de {milhar(total)}
        </span>
      </div>
      <div className="track">
        <i style={{ transform: `scaleX(${frac})` }} />
      </div>
      <small>É possível fechar esta janela: você será avisado no sino quando o pacote estiver pronto.</small>
    </div>
  );
}

// ---------- Envio automático ----------

function Automatico() {
  const toast = useToast();
  const qc = useQueryClient();
  const me = useMe().data;
  const cfg = useQuery({ queryKey: ["pacote-config"], queryFn: () => api.call(api.client.GET("/fiscal/pacote-contador/config")) });
  const lojas = useQuery({ queryKey: ["pacote-lojas"], queryFn: () => api.call(api.client.GET("/fiscal/pacote-contador/contagem", { params: { query: { mes: mesAnterior() } } })) });
  const [f, setF] = useState<{ ativo: boolean; dia: number; email: string; copia: boolean; copiaTocada?: boolean; lojas: string[] | null; c: Conteudo } | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  const [conteudoAberto, setConteudoAberto] = useState(false);
  const d = cfg.data;
  useEffect(() => {
    if (d && !f) setF({ ativo: d.ativo, dia: d.dia, email: d.email, copia: !!d.copia_para, lojas: d.loja_ids.length ? d.loja_ids : null, c: d.conteudo });
  }, [d]); // eslint-disable-line react-hooks/exhaustive-deps -- preenche só quando chega o agendamento; não sobrescreve o que a pessoa editou
  const todas = lojas.data?.lojas ?? [];
  const resumoConteudo = useMemo(() => {
    if (!f) return "";
    const tipos = [f.c.nfe && "NF-e", f.c.nfce && "NFC-e", f.c.nfse && "NFS-e"].filter(Boolean).join(", ");
    return `${tipos || "Nenhuma nota emitida"}${f.c.recebidas ? " e NF-e recebidas" : ""}, com eventos`;
  }, [f]);
  // sem isto a falha deixava o Spinner girando para sempre (TD-ERRO-LISTAS-c)
  if (!f && estadoDaLista(cfg, false) === "erro") return <ErroCarregar q={cfg} oque="o agendamento" />;
  if (cfg.isLoading || !f) return <Spinner />;

  const salvar = async () => {
    const e: Record<string, string> = {};
    if (f.ativo && !emailValido(f.email)) e.email = MSG_EMAIL;
    setErros(e);
    if (Object.keys(e).length) return;
    setSalvando(true);
    // as lojas gravadas que a pessoa não vê não vão no pedido (seria 403); o servidor as mantém
    // [] = todas; com loja escondida gravada, a lista vai mesmo com todas as visíveis marcadas, para a escolha não se perder
    const minhas = f.lojas?.filter((l) => todas.some((x) => x.id === l));
    try {
      const r = await api.call(
        api.client.PUT("/fiscal/pacote-contador/config", {
          body: { ativo: f.ativo, dia: f.dia, email: f.email.trim(), copia_para: !f.copiaTocada ? (d?.copia_para ?? "") : f.copia && me?.email ? me.email : "", loja_ids: minhas && (minhas.length < todas.length || (minhas.length > 0 && minhas.length < (f.lojas?.length ?? 0))) ? minhas : [], conteudo: f.c },
        }),
      );
      qc.setQueryData(["pacote-config"], r);
      toast(r.ativo && r.proximo_envio ? `Envio automático salvo. Próximo: ${dataLonga(r.proximo_envio.data)}.` : "Envio automático desativado.");
    } catch (x) {
      if (x instanceof ApiError && temErrosDeCampo(x)) setErros(x.fields);
      else toast(msgErroSimples(x, "Não foi possível salvar."), "erro");
    } finally {
      setSalvando(false);
    }
  };
  const proximo = d?.proximo_envio;
  const lojasSel = f.lojas ?? todas.map((l) => l.id);
  return (
    <>
      <div className="pc-sw">
        <div>
          <b>Enviar o pacote todo mês</b>
          <small>Com as notas do mês anterior, no dia selecionado, para o e-mail do contador.</small>
        </div>
        <Switch checked={f.ativo} onChange={(v) => setF({ ...f, ativo: v })} label="Enviar o pacote todo mês" />
      </div>
      {f.ativo && (
        <div className="pc-campos" data-testid="pacote-auto-campos">
          <div className="pc-grid">
            <Field label="Dia do envio" hint="De 1 a 28, às 8h.">
              <Select value={String(f.dia)} onChange={(e) => setF({ ...f, dia: Number(e.target.value) })} options={Array.from({ length: 28 }, (_, i) => ({ value: String(i + 1), label: `Dia ${i + 1}` }))} aria-label="Dia do envio" data-testid="pacote-dia" />
            </Field>
            <Field label="E-mail do contador" error={erros.email}>
              <Input kind="email" type="email" inputMode="email" value={f.email} onChange={(e) => setF({ ...f, email: e.target.value })} aria-label="E-mail do contador" aria-invalid={!!erros.email} data-testid="pacote-auto-email" />
            </Field>
          </div>
          {me?.email && (
            <label className="pc-ck">
              <input type="checkbox" checked={f.copia} onChange={(e) => setF({ ...f, copia: e.target.checked, copiaTocada: true })} />
              {!f.copiaTocada && d?.copia_para && d.copia_para.toLowerCase() !== me.email.toLowerCase() ? `Enviar uma cópia para ${d.copia_para}` : `Enviar uma cópia para mim (${me.email})`}
            </label>
          )}
          <fieldset className="pc-fs">
            <legend>Lojas</legend>
            <label className="pc-ck">
              <input type="checkbox" checked={lojasSel.length === todas.length} onChange={(e) => setF({ ...f, lojas: e.target.checked ? null : [] })} />
              <span>Todas as lojas</span>
            </label>
            <ErroOpcoes q={lojas} oque="as lojas" />
            {todas.map((l) => (
              <label key={l.id} className="pc-ck">
                <input type="checkbox" checked={lojasSel.includes(l.id)} onChange={(e) => setF({ ...f, lojas: e.target.checked ? [...lojasSel, l.id] : lojasSel.filter((x) => x !== l.id) })} />
                <span>
                  {l.nome}
                  {l.cnpj && <small>{l.cnpj}</small>}
                </span>
              </label>
            ))}
            {erros.loja_ids && <small className="err">{erros.loja_ids}</small>}
          </fieldset>
          <div className="fis-total pc-total">
            <FileArchive className="ic" />
            <div style={{ flex: 1 }}>
              <b>{resumoConteudo}</b>
              <small>Resumo em {[f.c.resumo_pdf && "PDF", f.c.resumo_csv && "CSV"].filter(Boolean).join(" e ") || "nenhum formato"}</small>
            </div>
            <button className="btn sm" onClick={() => setConteudoAberto(!conteudoAberto)} aria-expanded={conteudoAberto}>
              Alterar
            </button>
          </div>
          {conteudoAberto && (
            <fieldset className="pc-fs">
              <legend>Conteúdo do pacote</legend>
              {(
                [
                  ["nfe", "NF-e emitidas"],
                  ["nfce", "NFC-e emitidas"],
                  ["nfse", "NFS-e emitidas"],
                  ["recebidas", "NF-e recebidas (compras)"],
                  ["resumo_pdf", "Resumo do mês em PDF"],
                  ["resumo_csv", "Resumo do mês em CSV"],
                ] as const
              ).map(([chave, rotulo]) => (
                <label key={chave} className="pc-ck">
                  <input type="checkbox" checked={f.c[chave]} onChange={(e) => setF({ ...f, c: { ...f.c, [chave]: e.target.checked } })} />
                  <span>{rotulo}</span>
                </label>
              ))}
              {erros.conteudo && <small className="err">{erros.conteudo}</small>}
            </fieldset>
          )}
          {proximo && d?.ativo && (
            <div className="alert pc-alerta info" data-testid="pacote-proximo">
              <CalendarBlank className="ic" />
              <div>
                Próximo envio: <b>{dataLonga(proximo.data)}</b>, com as notas de {proximo.mes_nome.split(" ")[0]}. Em caso de falha no envio, há aviso no sino.
              </div>
            </div>
          )}
          {d && !d.email_disponivel && (
            <div className="alert pc-alerta aviso">
              <Warning className="ic" />
              <div>
                O envio de e-mails não está configurado. Configure em <Link to="/configuracoes/emails">Configurações › E-mails</Link> para o envio automático funcionar.
              </div>
            </div>
          )}
        </div>
      )}
      <div className="pc-foot">
        <span style={{ flex: 1 }} />
        <Button className="btn primary" carregando={salvando} onClick={salvar} data-testid="pacote-salvar-auto">
          Salvar
        </Button>
      </div>
    </>
  );
}

const dataLonga = (iso: string) => {
  const [a, m, d] = iso.split("-").map(Number);
  return `${d} de ${mesAno(a, m - 1)}`;
};

// ---------- Histórico ----------

function Historico({ irGerar }: { irGerar: () => void }) {
  const toast = useToast();
  const { baixar, baixando } = useBaixarArquivo();
  const qc = useQueryClient();
  const [ocupado, setOcupado] = useState<string | null>(null);
  const [linkDe, setLinkDe] = useState<Pacote | null>(null); // LINK-01
  const podeLink = useCan()("fiscal.pacote_contador");
  const lista = useQuery({
    queryKey: ["pacotes-contador"],
    queryFn: () => api.call(api.client.GET("/fiscal/pacote-contador")),
    refetchInterval: (q) => (q.state.data?.some((x) => x.status === "gerando") ? 1500 : false),
  });
  if (lista.isLoading) return <Spinner />;
  if (estadoDaLista(lista, false) === "erro") return <ErroCarregar q={lista} oque="os pacotes gerados" />;
  const itens = lista.data ?? [];
  if (itens.length === 0)
    return (
      <div className="pc-vazio" data-testid="pacote-hist-vazio">
        <ClockCounterClockwise className="ic lg" />
        <b>Nenhum pacote gerado ainda</b>
        <p>Cada pacote baixado, enviado manualmente ou automaticamente aparece aqui, com o resultado do envio.</p>
        <button className="btn" onClick={irGerar}>
          Gerar o primeiro pacote
        </button>
      </div>
    );
  const reenviar = async (x: Pacote) => {
    setOcupado(x.id);
    try {
      await api.call(api.client.POST("/fiscal/pacote-contador/{id}/reenviar", { params: { path: { id: x.id } } }));
      toast(`Pacote reenviado para ${x.email_para}`);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível reenviar."), "erro");
    } finally {
      setOcupado(null);
      void qc.invalidateQueries({ queryKey: ["pacotes-contador"] });
    }
  };
  const baixarPacote = (x: Pacote) =>
    baixar(`/fiscal/pacote-contador/${x.id}/arquivo`, { nomeArquivo: (sugerido) => sugerido || x.nome_arquivo, falha: "Não foi possível baixar o pacote." });
  const COMO: Record<string, string> = { baixado: "Baixado", email: "E-mail", automatico: "Automático" };
  const acao = (x: Pacote) =>
    x.situacao === "falhou" && x.email_para && x.arquivo_disponivel ? (
      <Button className="btn sm" carregando={ocupado === x.id} onClick={() => reenviar(x)}>
        <ArrowsClockwise className="ic" />
        Reenviar
      </Button>
    ) : x.arquivo_disponivel && x.status === "pronto" ? (
      <span className="pc-acoes">
        <button className="icon-btn" aria-label={`Baixar novamente ${x.mes_nome}`} title="Baixar novamente" onClick={() => baixarPacote(x)} disabled={baixando}>
          <DownloadSimple className="ic" />
        </button>
        {!lerSuporte() && (
          <button className="icon-btn" aria-label={`Link do pacote de ${x.mes_nome}`} title="Link do pacote" onClick={() => setLinkDe(x)}>
            <LinkSimple className="ic" />
          </button>
        )}
      </span>
    ) : null;
  return (
    <>
      <div className="pc-hist" data-testid="pacote-historico">
        <table aria-label="Histórico" className="t">
          <thead>
            <tr>
              <th>Mês</th>
              <th>Lojas</th>
              <th className="r">XML</th>
              <th>Forma de envio</th>
              <th>Data</th>
              <th>Situação</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {itens.map((x) => (
              <tr key={x.id} data-testid="pacote-linha">
                <td>
                  <b>{x.mes_nome}</b>
                </td>
                <td>{x.lojas}</td>
                <td className="r num">{milhar(x.qtd_xml)}</td>
                <td>
                  {COMO[x.como]}
                  <small title={x.email_para || x.ator_nome}>{x.email_para || x.ator_nome}</small>
                </td>
                <td className="num">{dataHoraBR(x.criado_em)}</td>
                <td>
                  <SeloSituacao p={x} />
                  {(x.envio_erro || x.erro) && <small>{x.envio_erro || x.erro}</small>}
                </td>
                <td className="r">{acao(x)}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <div className="pc-cards">
          {itens.map((x) => (
            <div key={x.id} className="pc-card">
              <div className="l1">
                <b>{x.mes_nome}</b>
                <SeloSituacao p={x} />
              </div>
              <div className="l2">
                <span>{x.lojas}</span>
                <span className="num">{milhar(x.qtd_xml)} XML</span>
                <span>{COMO[x.como]}</span>
                <span className="num">{dataHoraBR(x.criado_em)}</span>
              </div>
              {(x.envio_erro || x.erro) && <small className="muted">{x.envio_erro || x.erro}</small>}
              <div className="l3">{acao(x)}</div>
            </div>
          ))}
        </div>
      </div>
      <Modal open={!!linkDe} onClose={() => setLinkDe(null)} title={`Link do pacote${linkDe ? ` de ${linkDe.mes_nome}` : ""}`}>
        {linkDe && <LinkPublico tipo="pacote_contador" id={linkDe.id} pode={podeLink} mostrarLink />}
      </Modal>
      <div className="pc-foot">
        <small className="muted">São armazenados os últimos 12 meses.</small>
      </div>
    </>
  );
}
