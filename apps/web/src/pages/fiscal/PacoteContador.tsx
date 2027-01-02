import { ArrowsClockwise, CalendarBlank, CheckCircle, ClockCounterClockwise, DownloadSimple, Envelope, FileArchive, FileX, Info, LinkSimple, PaperPlaneTilt, Warning } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { dataHoraBR, plural } from "../../lib/format";
import { listaMeses } from "../../lib/datas";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { lerSuporte } from "../../lib/suporte";
import { Button, Field, Input, Modal, Motivo, Select, Spinner, Switch, Tabs, ThAcoes } from "../../ui/ui";
import { ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import "./fiscal.css";
import { tamanhoArquivo } from "../../lib/numeros";
import { LinkPublico } from "../../ui/LinkPublico";
import {
  dataLongaPacote, milharPacote, nomeMesPacote, usePacoteAutomatico, usePacoteGerar, usePacoteHistorico,
  type AbaPacote, type Pacote,
} from "./pacoteContadorRegras";

function SeloSituacao({ p }: { p: Pacote }) {
  const m: Record<string, [string, string]> = { gerando: ["Gerando", "azul"], pronto: ["Pronto", "cinza"], baixado: ["Baixado", "cinza"], enviado: ["Enviado", "verde"], falhou: ["Falhou", "vermelho"] };
  const [nome, cor] = m[p.situacao] ?? [p.situacao, "cinza"];
  return <span className={`status sit-${cor}`}>{nome}</span>;
}

export default function PacoteContador({ onClose, aba: abaInicial = "gerar" }: { onClose: () => void; aba?: AbaPacote }) {
  const [aba, setAba] = useEstadoDaTela<AbaPacote>("pacote-contador:aba", abaInicial);
  return (
    <Modal open onClose={onClose} title="Pacote do contador" wide footer={null}>
      <div className="pc">
        <Tabs<AbaPacote>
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
  const s = usePacoteGerar(irHistorico);
  const k = s.k;
  const qtd = (v?: number) => (s.contagem.isLoading || (v === undefined && !s.contagem.isError) ? <span className="sk" style={{ width: 56, height: 12 }} aria-hidden /> : v === undefined ? <span className="pc-qtd">—</span> : <span className="pc-qtd"><b>{milharPacote(v)}</b> XML</span>);

  if (s.passo === "email") {
    const semEmail = k && !k.email_disponivel;
    return (
      <>
        {s.nodeConfirm}
        <div className="fis-total pc-total" data-testid="pacote-resumo-email">
          <FileArchive className="ic" />
          <div style={{ flex: 1 }}>
            <b>
              {nomeMesPacote(s.mes)} · {s.lojasPedidas ? `${s.lojasPedidas.length} ${plural(s.lojasPedidas.length, "loja", "lojas")}` : "todas as lojas"} · {milharPacote(k?.total_xml ?? 0)} XML
            </b>
            <small>ZIP de cerca de {tamanhoArquivo(k?.bytes_estimados ?? 0)}, com o resumo em PDF e CSV</small>
          </div>
        </div>
        <Field label="E-mail do contador" error={s.erroPara} hint="Fica salvo para os próximos envios.">
          <Input kind="email" type="email" inputMode="email" autoComplete="email" value={s.para} onChange={(e) => s.setPara(e.target.value)} aria-label="E-mail do contador" data-testid="pacote-email-para" />
        </Field>
        {s.me?.email && (
          <label className="pc-ck">
            <input type="checkbox" checked={s.copia} onChange={(e) => s.setCopia(e.target.checked)} />
            Enviar uma cópia para mim ({s.me.email})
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
          <button className="btn ghost" onClick={() => s.setPasso("form")} disabled={s.gerando}>
            Voltar
          </button>
          <span style={{ flex: 1 }} />
          {semEmail && (
            <button className="btn" onClick={() => (s.setPasso("form"), void s.iniciar(false))}>
              <DownloadSimple className="ic" />
              Baixar ZIP
            </button>
          )}
          <Button className="btn primary" carregando={s.enviando || s.gerando} disabled={!!semEmail} title={semEmail ? "Configure o envio de e-mails" : undefined} aria-describedby={semEmail ? "pacote-enviar-motivo" : undefined} onClick={() => void s.iniciar(true)} data-testid="pacote-enviar">
            <PaperPlaneTilt className="ic" />
            Enviar
          </Button>
          {semEmail && <Motivo id="pacote-enviar-motivo">Configure o envio de e-mails</Motivo>}
        </div>
        {s.gerando && <Progresso p={s.p} />}
        {s.gerando && <ErroOpcoes q={s.acompanha} oque="o andamento do pacote" />}
      </>
    );
  }

  return (
    <>
      {s.nodeConfirm}
      <div className="pc-grid">
        <Field label="Mês" hint="Pela data de emissão (e de entrada, nas recebidas).">
          <Select value={s.mes} onChange={(e) => s.setMes(e.target.value)} options={listaMeses(13).map((m) => ({ value: m, label: nomeMesPacote(m) }))} aria-label="Mês" data-testid="pacote-mes" disabled={s.gerando} />
        </Field>
        <fieldset className="pc-fs" disabled={s.gerando}>
          <legend>Lojas</legend>
          <label className="pc-ck">
            <input type="checkbox" checked={s.todasMarcadas} onChange={(e) => s.setSel(e.target.checked ? s.lojasTodas.map((l) => l.id) : [])} data-testid="pacote-todas-lojas" />
            <span>Todas as lojas</span>
          </label>
          {s.lojasTodas.map((l) => (
            <label key={l.id} className="pc-ck">
              <input type="checkbox" checked={s.sel?.includes(l.id) ?? false} onChange={(e) => s.alterarLoja(l.id, e.target.checked)} />
              <span>
                {l.nome}
                {l.cnpj && <small>{l.cnpj}</small>}
              </span>
            </label>
          ))}
          {s.lojasTodas.length === 0 && <span className="sk" style={{ width: 120, height: 12 }} aria-hidden />}
        </fieldset>
      </div>
      <fieldset className="pc-fs" disabled={s.gerando}>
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
            <input type="checkbox" checked={s.c[chave]} onChange={(e) => s.setC({ ...s.c, [chave]: e.target.checked })} data-testid={`pacote-inclui-${chave}`} />
            <span>{rotulo}</span>
            {qtd(n)}
          </label>
        ))}
        <div className="pc-nota">Cancelamentos, cartas de correção e inutilizações são incluídos, com os XML dos eventos.</div>
        <label className="pc-ck">
          <input type="checkbox" checked={s.c.resumo_pdf} onChange={(e) => s.setC({ ...s.c, resumo_pdf: e.target.checked })} />
          <span>Resumo do mês em PDF</span>
        </label>
        <label className="pc-ck">
          <input type="checkbox" checked={s.c.resumo_csv} onChange={(e) => s.setC({ ...s.c, resumo_csv: e.target.checked })} />
          <span>Resumo do mês em CSV</span>
        </label>
      </fieldset>

      {estadoDaLista(s.contagem, false) === "erro" && <ErroCarregar q={s.contagem} oque="a contagem das notas" />}
      {s.vazio ? (
        <div className="pc-vazio" data-testid="pacote-vazio">
          <FileX className="ic lg" />
          <b>Nenhuma nota em {nomeMesPacote(s.mes).toLowerCase()} nas lojas selecionadas</b>
          <p>{s.mes === listaMeses(13)[0] ? "O mês ainda está em andamento. Selecione outro mês ou outras lojas." : "Selecione outro mês ou outras lojas."}</p>
        </div>
      ) : (
        k && (
          <div className="fis-total pc-total" data-testid="pacote-total">
            <FileArchive className="ic" />
            <div style={{ flex: 1 }}>
              <b>
                {milharPacote(k.total_xml)} XML de notas · {milharPacote(k.total_eventos)} evento{k.total_eventos === 1 ? "" : "s"}
              </b>
              <small>ZIP de cerca de {tamanhoArquivo(k.bytes_estimados)}{s.c.resumo_pdf || s.c.resumo_csv ? `, com o resumo em ${[s.c.resumo_pdf && "PDF", s.c.resumo_csv && "CSV"].filter(Boolean).join(" e ")}` : ""}</small>
            </div>
          </div>
        )
      )}
      {k && k.em_digitacao > 0 && (
        <div className="alert pc-alerta aviso" data-testid="pacote-aviso-digitacao">
          <Warning className="ic" />
          <div>
            <b>
              {k.em_digitacao} nota{k.em_digitacao === 1 ? "" : "s"} de {nomeMesPacote(s.mes).split(" ")[0].toLowerCase()} {k.em_digitacao === 1 ? "está" : "estão"} em digitação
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

      {s.gerando && <Progresso p={s.p} />}
      {s.gerando && <ErroOpcoes q={s.acompanha} oque="o andamento do pacote" />}
      {s.pronto && (
        <div className="pc-pronto" data-testid="pacote-pronto">
          <CheckCircle className="ic lg" weight="fill" />
          <div className="nm">
            <b>{s.pronto.nome_arquivo}</b>
            <small className="num">
              {tamanhoArquivo(s.pronto.bytes)} · {milharPacote(s.pronto.qtd_xml)} XML · {milharPacote(s.pronto.qtd_eventos)} eventos
            </small>
          </div>
          <button className="btn" onClick={() => void s.baixarPacote(s.pronto!)} disabled={s.baixando}>
            <DownloadSimple className="ic" />
            Baixar novamente
          </button>
        </div>
      )}

      <div className="pc-foot">
        <button className="btn" disabled={s.travado} onClick={() => s.setPasso("email")} data-testid="pacote-ir-email">
          <Envelope className="ic" />
          Enviar por e-mail
        </button>
        <span style={{ flex: 1 }} />
        <Button className="btn primary" disabled={s.travado} carregando={s.enviando || s.gerando} onClick={() => (s.pronto ? (s.setPronto(null), s.setPedido(null)) : void s.iniciar(false))} data-testid="pacote-baixar">
          <DownloadSimple className="ic" />
          {s.pronto ? "Gerar outro" : "Baixar ZIP"}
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
          {milharPacote(p?.progresso ?? 0)} de {milharPacote(total)}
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
  const s = usePacoteAutomatico();
  if (!s.f && estadoDaLista(s.cfg, false) === "erro") return <ErroCarregar q={s.cfg} oque="o agendamento" />;
  if (s.cfg.isLoading || !s.f) return <Spinner />;
  const f = s.f;
  const d = s.d;
  const proximo = d?.proximo_envio;
  const lojasSel = f.lojas ?? s.todas.map((l) => l.id);
  return (
    <>
      <div className="pc-sw">
        <div>
          <b>Enviar o pacote todo mês</b>
          <small>Com as notas do mês anterior, no dia selecionado, para o e-mail do contador.</small>
        </div>
        <Switch checked={f.ativo} onChange={(v) => s.setF({ ...f, ativo: v })} label="Enviar o pacote todo mês" />
      </div>
      {f.ativo && (
        <div className="pc-campos" data-testid="pacote-auto-campos">
          <div className="pc-grid">
            <Field label="Dia do envio" hint="De 1 a 28, às 8h.">
              <Select value={String(f.dia)} onChange={(e) => s.setF({ ...f, dia: Number(e.target.value) })} options={Array.from({ length: 28 }, (_, i) => ({ value: String(i + 1), label: `Dia ${i + 1}` }))} aria-label="Dia do envio" data-testid="pacote-dia" />
            </Field>
            <Field label="E-mail do contador" error={s.erros.email}>
              <Input kind="email" type="email" inputMode="email" value={f.email} onChange={(e) => s.setF({ ...f, email: e.target.value })} aria-label="E-mail do contador" aria-invalid={!!s.erros.email} data-testid="pacote-auto-email" />
            </Field>
          </div>
          {s.me?.email && (
            <label className="pc-ck">
              <input type="checkbox" checked={f.copia} onChange={(e) => s.setF({ ...f, copia: e.target.checked, copiaTocada: true })} />
              {!f.copiaTocada && d?.copia_para && d.copia_para.toLowerCase() !== s.me.email.toLowerCase() ? `Enviar uma cópia para ${d.copia_para}` : `Enviar uma cópia para mim (${s.me.email})`}
            </label>
          )}
          <fieldset className="pc-fs">
            <legend>Lojas</legend>
            <label className="pc-ck">
              <input type="checkbox" checked={lojasSel.length === s.todas.length} onChange={(e) => s.setF({ ...f, lojas: e.target.checked ? null : [] })} />
              <span>Todas as lojas</span>
            </label>
            <ErroOpcoes q={s.lojas} oque="as lojas" />
            {s.todas.map((l) => (
              <label key={l.id} className="pc-ck">
                <input type="checkbox" checked={lojasSel.includes(l.id)} onChange={(e) => s.setF({ ...f, lojas: e.target.checked ? [...lojasSel, l.id] : lojasSel.filter((x) => x !== l.id) })} />
                <span>
                  {l.nome}
                  {l.cnpj && <small>{l.cnpj}</small>}
                </span>
              </label>
            ))}
            {s.erros.loja_ids && <small className="err">{s.erros.loja_ids}</small>}
          </fieldset>
          <div className="fis-total pc-total">
            <FileArchive className="ic" />
            <div style={{ flex: 1 }}>
              <b>{s.resumoConteudo}</b>
              <small>Resumo em {[f.c.resumo_pdf && "PDF", f.c.resumo_csv && "CSV"].filter(Boolean).join(" e ") || "nenhum formato"}</small>
            </div>
            <button className="btn sm" onClick={() => s.setConteudoAberto(!s.conteudoAberto)} aria-expanded={s.conteudoAberto}>
              Alterar
            </button>
          </div>
          {s.conteudoAberto && (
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
                  <input type="checkbox" checked={f.c[chave]} onChange={(e) => s.setF({ ...f, c: { ...f.c, [chave]: e.target.checked } })} />
                  <span>{rotulo}</span>
                </label>
              ))}
              {s.erros.conteudo && <small className="err">{s.erros.conteudo}</small>}
            </fieldset>
          )}
          {proximo && d?.ativo && (
            <div className="alert pc-alerta info" data-testid="pacote-proximo">
              <CalendarBlank className="ic" />
              <div>
                Próximo envio: <b>{dataLongaPacote(proximo.data)}</b>, com as notas de {proximo.mes_nome.split(" ")[0]}. Em caso de falha no envio, há aviso no sino.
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
        <Button className="btn primary" carregando={s.salvando} onClick={() => void s.salvar()} data-testid="pacote-salvar-auto">
          Salvar
        </Button>
      </div>
    </>
  );
}

// ---------- Histórico ----------

function Historico({ irGerar }: { irGerar: () => void }) {
  const s = usePacoteHistorico();
  if (s.lista.isLoading) return <Spinner />;
  if (estadoDaLista(s.lista, false) === "erro") return <ErroCarregar q={s.lista} oque="os pacotes gerados" />;
  if (s.itens.length === 0)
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
  const COMO: Record<string, string> = { baixado: "Baixado", email: "E-mail", automatico: "Automático" };
  const acao = (x: Pacote) =>
    x.situacao === "falhou" && x.email_para && x.arquivo_disponivel ? (
      <Button className="btn sm" carregando={s.ocupadoId === x.id} onClick={() => void s.reenviar(x)}>
        <ArrowsClockwise className="ic" />
        Reenviar
      </Button>
    ) : x.arquivo_disponivel && x.status === "pronto" ? (
      <span className="pc-acoes">
        <button className="icon-btn" aria-label={`Baixar novamente ${x.mes_nome}`} title="Baixar novamente" onClick={() => void s.baixarPacote(x)} disabled={s.baixando}>
          <DownloadSimple className="ic" />
        </button>
        {!lerSuporte() && (
          <button className="icon-btn" aria-label={`Link do pacote de ${x.mes_nome}`} title="Link do pacote" onClick={() => s.setLinkDe(x)}>
            <LinkSimple className="ic" />
          </button>
        )}
      </span>
    ) : null;
  return (
    <>
      {s.nodeConfirm}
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
            {s.itens.map((x) => (
              <tr key={x.id} data-testid="pacote-linha">
                <td>
                  <b>{x.mes_nome}</b>
                </td>
                <td>{x.lojas}</td>
                <td className="r num">{milharPacote(x.qtd_xml)}</td>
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
          {s.itens.map((x) => (
            <div key={x.id} className="pc-card">
              <div className="l1">
                <b>{x.mes_nome}</b>
                <SeloSituacao p={x} />
              </div>
              <div className="l2">
                <span>{x.lojas}</span>
                <span className="num">{milharPacote(x.qtd_xml)} XML</span>
                <span>{COMO[x.como]}</span>
                <span className="num">{dataHoraBR(x.criado_em)}</span>
              </div>
              {(x.envio_erro || x.erro) && <small className="muted">{x.envio_erro || x.erro}</small>}
              <div className="l3">{acao(x)}</div>
            </div>
          ))}
        </div>
      </div>
      <Modal open={!!s.linkDe} onClose={() => s.setLinkDe(null)} title={`Link do pacote${s.linkDe ? ` de ${s.linkDe.mes_nome}` : ""}`}>
        {s.linkDe && <LinkPublico tipo="pacote_contador" id={s.linkDe.id} pode={s.podeLink} mostrarLink />}
      </Modal>
      <div className="pc-foot">
        <small className="muted">São armazenados os últimos 12 meses.</small>
      </div>
    </>
  );
}
