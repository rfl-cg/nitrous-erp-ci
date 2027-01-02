// Pacote do contador no celular (CEL-15B): `Folha` com abas `Tabs` (`.cel-partes`), compartilhando todas as regras via `pacoteContadorRegras.ts`.
import { ArrowsClockwise, CalendarBlank, CheckCircle, ClockCounterClockwise, DownloadSimple, Envelope, FileArchive, FileX, Info, LinkSimple, PaperPlaneTilt, Warning } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { listaMeses } from "../../../lib/datas";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { dataHoraBR, plural } from "../../../lib/format";
import { tamanhoArquivo } from "../../../lib/numeros";
import { lerSuporte } from "../../../lib/suporte";
import { Folha } from "../../../ui/celular/Folha";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { ErroCarregar, ErroOpcoes, estadoDaLista } from "../../../ui/ErroCarregar";
import { LinkPublico } from "../../../ui/LinkPublico";
import { Button, Field, Input, Motivo, Select, Spinner, Switch, Tabs } from "../../../ui/ui";
import {
  dataLongaPacote, milharPacote, nomeMesPacote, usePacoteAutomatico, usePacoteGerar, usePacoteHistorico,
  type AbaPacote, type Pacote,
} from "../pacoteContadorRegras";
import "../../../ui/celular/formulario.css";
import "./cel-15b.css";

function SeloPacote({ p }: { p: Pacote }) {
  const m: Record<string, [string, string]> = { gerando: ["Gerando", "info"], pronto: ["Pronto", "neutro"], baixado: ["Baixado", "neutro"], enviado: ["Enviado", "sucesso"], falhou: ["Falhou", "perigo"] };
  const [nome, tom] = m[p.situacao] ?? [p.situacao, "neutro"];
  return <span className="cel-situacao" data-tom={tom}>{nome}</span>;
}

function ProgressoCel({ p }: { p?: Pacote }) {
  const total = p?.total ?? 0;
  const frac = total > 0 ? Math.min(1, (p?.progresso ?? 0) / total) : 0;
  return (
    <div className="f15b-prog" role="status" aria-live="polite" data-testid="pacote-progresso">
      <div className="f15b-prog-topo">
        <b>Reunindo os XML…</b>
        <span className="f15b-num">{milharPacote(p?.progresso ?? 0)} de {milharPacote(total)}</span>
      </div>
      <div className="f15b-prog-track"><i style={{ transform: `scaleX(${frac})` }} /></div>
      <small className="f15b-mudo">É possível fechar esta janela: você será avisado no sino quando o pacote estiver pronto.</small>
    </div>
  );
}

function GerarCel({ irHistorico }: { irHistorico: () => void }) {
  const s = usePacoteGerar(irHistorico);
  const k = s.k;
  const qtd = (v?: number) => (s.contagem.isLoading || (v === undefined && !s.contagem.isError) ? <span className="skeleton" style={{ width: 56, height: 12, display: "inline-block" }} aria-hidden /> : v === undefined ? <span className="f15b-mudo">—</span> : <span className="f15b-num"><b>{milharPacote(v)}</b> XML</span>);

  if (s.passo === "email") {
    const semEmail = k && !k.email_disponivel;
    return (
      <div className="f15b-form">
        {s.nodeConfirm}
        <div className="f15b-aviso" data-tom="info" data-testid="pacote-resumo-email">
          <b>{nomeMesPacote(s.mes)} · {s.lojasPedidas ? `${s.lojasPedidas.length} ${plural(s.lojasPedidas.length, "loja", "lojas")}` : "todas as lojas"} · {milharPacote(k?.total_xml ?? 0)} XML</b>
          <span className="f15b-mudo">ZIP de cerca de {tamanhoArquivo(k?.bytes_estimados ?? 0)}, com o resumo em PDF e CSV</span>
        </div>
        <Field label="E-mail do contador" error={s.erroPara} hint="Fica salvo para os próximos envios.">
          <Input kind="email" type="email" inputMode="email" autoComplete="email" value={s.para} onChange={(e) => s.setPara(e.target.value)} aria-label="E-mail do contador" data-testid="pacote-email-para" />
        </Field>
        {s.me?.email && (
          <label className="f15b-check">
            <input type="checkbox" checked={s.copia} onChange={(e) => s.setCopia(e.target.checked)} />
            <span>Enviar uma cópia para mim ({s.me.email})</span>
          </label>
        )}
        {semEmail ? (
          <div className="f15b-aviso" data-tom="perigo" role="alert" data-testid="pacote-sem-email">
            <div className="f15b-aviso-topo"><Warning aria-hidden="true" /><span>O envio de e-mails não está configurado.</span></div>
            <span>Configure em <Link to="/configuracoes/emails">Configurações › E-mails</Link>. Até lá, é possível baixar o ZIP e enviá-lo por conta própria.</span>
          </div>
        ) : (
          <p className="f15b-mudo">Acima de 20 MB, o e-mail leva um link para baixar, com a validade dos links do pacote (padrão 90 dias), em vez do anexo.</p>
        )}
        <div className="f15b-acoes">
          <Button type="button" className="cel-bt" onClick={() => s.setPasso("form")} disabled={s.gerando}>Voltar</Button>
          {semEmail && (
            <Button type="button" className="cel-bt" onClick={() => { s.setPasso("form"); void s.iniciar(false); }}>
              <DownloadSimple className="ic" />
              Baixar ZIP
            </Button>
          )}
          <Button type="button" className="cel-bt primary" carregando={s.enviando || s.gerando} disabled={!!semEmail} title={semEmail ? "Configure o envio de e-mails" : undefined} aria-describedby={semEmail ? "pacote-enviar-motivo" : undefined} onClick={() => void s.iniciar(true)} data-testid="pacote-enviar">
            <PaperPlaneTilt className="ic" />
            Enviar
          </Button>
          {semEmail && <Motivo id="pacote-enviar-motivo">Configure o envio de e-mails</Motivo>}
        </div>
        {s.gerando && <ProgressoCel p={s.p} />}
        {s.gerando && <ErroOpcoes q={s.acompanha} oque="o andamento do pacote" />}
      </div>
    );
  }

  return (
    <div className="f15b-form">
      {s.nodeConfirm}
      <Field label="Mês" hint="Pela data de emissão (e de entrada, nas recebidas).">
        <Select value={s.mes} onChange={(e) => s.setMes(e.target.value)} options={listaMeses(13).map((m) => ({ value: m, label: nomeMesPacote(m) }))} aria-label="Mês" data-testid="pacote-mes" disabled={s.gerando} />
      </Field>

      <div className="cel-cartao f15b-cartao">
        <h3>Lojas</h3>
        <label className="f15b-check">
          <input type="checkbox" checked={s.todasMarcadas} disabled={s.gerando} onChange={(e) => s.setSel(e.target.checked ? s.lojasTodas.map((l) => l.id) : [])} data-testid="pacote-todas-lojas" />
          <span>Todas as lojas</span>
        </label>
        {s.lojasTodas.map((l) => (
          <label key={l.id} className="f15b-check">
            <input type="checkbox" checked={s.sel?.includes(l.id) ?? false} disabled={s.gerando} onChange={(e) => s.alterarLoja(l.id, e.target.checked)} />
            <span>{l.nome}{l.cnpj && <small>{l.cnpj}</small>}</span>
          </label>
        ))}
        {s.lojasTodas.length === 0 && <span className="skeleton" style={{ width: 120, height: 12, display: "inline-block" }} aria-hidden />}
      </div>

      <div className="cel-cartao f15b-cartao">
        <h3>Conteúdo do pacote</h3>
        {(
          [
            ["nfe", "NF-e emitidas", k?.nfe],
            ["nfce", "NFC-e emitidas", k?.nfce],
            ["nfse", "NFS-e emitidas", k?.nfse],
            ["recebidas", "NF-e recebidas (compras)", k?.recebidas],
          ] as const
        ).map(([chave, rotulo, n]) => (
          <label key={chave} className="f15b-check">
            <input type="checkbox" checked={s.c[chave]} disabled={s.gerando} onChange={(e) => s.setC({ ...s.c, [chave]: e.target.checked })} data-testid={`pacote-inclui-${chave}`} />
            <span>{rotulo}</span>
            {qtd(n)}
          </label>
        ))}
        <p className="f15b-mudo">Cancelamentos, cartas de correção e inutilizações são incluídos, com os XML dos eventos.</p>
        <label className="f15b-check">
          <input type="checkbox" checked={s.c.resumo_pdf} disabled={s.gerando} onChange={(e) => s.setC({ ...s.c, resumo_pdf: e.target.checked })} />
          <span>Resumo do mês em PDF</span>
        </label>
        <label className="f15b-check">
          <input type="checkbox" checked={s.c.resumo_csv} disabled={s.gerando} onChange={(e) => s.setC({ ...s.c, resumo_csv: e.target.checked })} />
          <span>Resumo do mês em CSV</span>
        </label>
      </div>

      {estadoDaLista(s.contagem, false) === "erro" && <ErroCarregar q={s.contagem} oque="a contagem das notas" />}

      {s.vazio ? (
        <div className="f15b-aviso" data-tom="info" data-testid="pacote-vazio">
          <div className="f15b-aviso-topo"><FileX aria-hidden="true" /><span>Nenhuma nota em {nomeMesPacote(s.mes).toLowerCase()} nas lojas selecionadas</span></div>
          <span className="f15b-mudo">{s.mes === listaMeses(13)[0] ? "O mês ainda está em andamento. Selecione outro mês ou outras lojas." : "Selecione outro mês ou outras lojas."}</span>
        </div>
      ) : (
        k && (
          <div className="f15b-aviso" data-tom="info" data-testid="pacote-total">
            <div className="f15b-aviso-topo"><FileArchive aria-hidden="true" /><span>{milharPacote(k.total_xml)} XML de notas · {milharPacote(k.total_eventos)} evento{k.total_eventos === 1 ? "" : "s"}</span></div>
            <span className="f15b-mudo">ZIP de cerca de {tamanhoArquivo(k.bytes_estimados)}{s.c.resumo_pdf || s.c.resumo_csv ? `, com o resumo em ${[s.c.resumo_pdf && "PDF", s.c.resumo_csv && "CSV"].filter(Boolean).join(" e ")}` : ""}</span>
          </div>
        )
      )}

      {k && k.em_digitacao > 0 && (
        <div className="f15b-aviso" data-testid="pacote-aviso-digitacao">
          <div className="f15b-aviso-topo"><Warning aria-hidden="true" /><span>{k.em_digitacao} nota{k.em_digitacao === 1 ? "" : "s"} em digitação</span></div>
          <span>Não {k.em_digitacao === 1 ? "entra" : "entram"} no pacote. Emita ou exclua antes, se o contador precisar delas.</span>
        </div>
      )}
      {k && k.fora_producao > 0 && (
        <div className="f15b-aviso" data-tom="info" data-testid="pacote-aviso-teste">
          <div className="f15b-aviso-topo"><Info aria-hidden="true" /><span>{k.fora_producao} nota{k.fora_producao === 1 ? "" : "s"} de homologação ou teste não são incluídas.</span></div>
        </div>
      )}
      {k && k.so_resumo > 0 && (
        <div className="f15b-aviso" data-tom="info" data-testid="pacote-aviso-resumo">
          <div className="f15b-aviso-topo"><Info aria-hidden="true" /><span>{k.so_resumo} nota{k.so_resumo === 1 ? "" : "s"} recebida{k.so_resumo === 1 ? "" : "s"} só com resumo da SEFAZ.</span></div>
          <span>Registre a ciência da operação para baixar o XML completo.</span>
        </div>
      )}

      {s.gerando && <ProgressoCel p={s.p} />}
      {s.gerando && <ErroOpcoes q={s.acompanha} oque="o andamento do pacote" />}

      {s.pronto && (
        <div className="f15b-aviso" data-tom="sucesso" data-testid="pacote-pronto">
          <div className="f15b-aviso-topo"><CheckCircle aria-hidden="true" weight="fill" /><span>{s.pronto.nome_arquivo}</span></div>
          <span className="f15b-num">{tamanhoArquivo(s.pronto.bytes)} · {milharPacote(s.pronto.qtd_xml)} XML · {milharPacote(s.pronto.qtd_eventos)} eventos</span>
          <div className="f15b-acoes">
            <Button type="button" className="cel-bt" onClick={() => void s.baixarPacote(s.pronto!)} disabled={s.baixando}>
              <DownloadSimple className="ic" />
              Baixar novamente
            </Button>
          </div>
        </div>
      )}

      <div className="f15b-acoes">
        <Button type="button" className="cel-bt" disabled={s.travado} onClick={() => s.setPasso("email")} data-testid="pacote-ir-email">
          <Envelope className="ic" />
          Enviar por e-mail
        </Button>
        <Button type="button" className="cel-bt primary" disabled={s.travado} carregando={s.enviando || s.gerando} onClick={() => (s.pronto ? (s.setPronto(null), s.setPedido(null)) : void s.iniciar(false))} data-testid="pacote-baixar">
          <DownloadSimple className="ic" />
          {s.pronto ? "Gerar outro" : "Baixar ZIP"}
        </Button>
      </div>
    </div>
  );
}

function AutomaticoCel() {
  const s = usePacoteAutomatico();
  if (!s.f && estadoDaLista(s.cfg, false) === "erro") return <ErroCarregar q={s.cfg} oque="o agendamento" />;
  if (s.cfg.isLoading || !s.f) return <Spinner />;
  const f = s.f;
  const d = s.d;
  const proximo = d?.proximo_envio;
  const lojasSel = f.lojas ?? s.todas.map((l) => l.id);

  return (
    <div className="f15b-form">
      <div className="cel-cartao f15b-cartao">
        <div className="f15b-sw-row">
          <div className="f15b-sw-tx">
            <strong>Enviar o pacote todo mês</strong>
            <small>Com as notas do mês anterior, no dia selecionado, para o e-mail do contador.</small>
          </div>
          <Switch checked={f.ativo} onChange={(v) => s.setF({ ...f, ativo: v })} label="Enviar o pacote todo mês" />
        </div>
      </div>

      {f.ativo && (
        <div className="f15b-form" data-testid="pacote-auto-campos">
          <Field label="Dia do envio" hint="De 1 a 28, às 8h.">
            <Select value={String(f.dia)} onChange={(e) => s.setF({ ...f, dia: Number(e.target.value) })} options={Array.from({ length: 28 }, (_, i) => ({ value: String(i + 1), label: `Dia ${i + 1}` }))} aria-label="Dia do envio" data-testid="pacote-dia" />
          </Field>
          <Field label="E-mail do contador" error={s.erros.email}>
            <Input kind="email" type="email" inputMode="email" value={f.email} onChange={(e) => s.setF({ ...f, email: e.target.value })} aria-label="E-mail do contador" aria-invalid={!!s.erros.email} data-testid="pacote-auto-email" />
          </Field>
          {s.me?.email && (
            <label className="f15b-check">
              <input type="checkbox" checked={f.copia} onChange={(e) => s.setF({ ...f, copia: e.target.checked, copiaTocada: true })} />
              <span>{!f.copiaTocada && d?.copia_para && d.copia_para.toLowerCase() !== s.me.email.toLowerCase() ? `Enviar uma cópia para ${d.copia_para}` : `Enviar uma cópia para mim (${s.me.email})`}</span>
            </label>
          )}
          <div className="cel-cartao f15b-cartao">
            <h3>Lojas</h3>
            <label className="f15b-check">
              <input type="checkbox" checked={lojasSel.length === s.todas.length} onChange={(e) => s.setF({ ...f, lojas: e.target.checked ? null : [] })} />
              <span>Todas as lojas</span>
            </label>
            <ErroOpcoes q={s.lojas} oque="as lojas" />
            {s.todas.map((l) => (
              <label key={l.id} className="f15b-check">
                <input type="checkbox" checked={lojasSel.includes(l.id)} onChange={(e) => s.setF({ ...f, lojas: e.target.checked ? [...lojasSel, l.id] : lojasSel.filter((x) => x !== l.id) })} />
                <span>{l.nome}{l.cnpj && <small>{l.cnpj}</small>}</span>
              </label>
            ))}
            {s.erros.loja_ids && <small className="err">{s.erros.loja_ids}</small>}
          </div>

          <Recolhivel titulo={`Conteúdo: ${s.resumoConteudo}`} classe="f15b-rec" aberta={s.conteudoAberto} aoAlternar={s.setConteudoAberto}>
            <div className="f15b-form">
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
                <label key={chave} className="f15b-check">
                  <input type="checkbox" checked={f.c[chave]} onChange={(e) => s.setF({ ...f, c: { ...f.c, [chave]: e.target.checked } })} />
                  <span>{rotulo}</span>
                </label>
              ))}
              {s.erros.conteudo && <small className="err">{s.erros.conteudo}</small>}
            </div>
          </Recolhivel>

          {proximo && d?.ativo && (
            <div className="f15b-aviso" data-tom="info" data-testid="pacote-proximo">
              <div className="f15b-aviso-topo"><CalendarBlank aria-hidden="true" /><span>Próximo envio: <b>{dataLongaPacote(proximo.data)}</b></span></div>
              <span>Com as notas de {proximo.mes_nome.split(" ")[0]}. Em caso de falha no envio, há aviso no sino.</span>
            </div>
          )}
          {d && !d.email_disponivel && (
            <div className="f15b-aviso">
              <div className="f15b-aviso-topo"><Warning aria-hidden="true" /><span>Envio de e-mails não configurado</span></div>
              <span>Configure em <Link to="/configuracoes/emails">Configurações › E-mails</Link> para o envio automático funcionar.</span>
            </div>
          )}
        </div>
      )}

      <div className="f15b-acoes">
        <Button type="button" className="cel-bt primary" carregando={s.salvando} onClick={() => void s.salvar()} data-testid="pacote-salvar-auto">
          Salvar
        </Button>
      </div>
    </div>
  );
}

function HistoricoCel({ irGerar }: { irGerar: () => void }) {
  const s = usePacoteHistorico();
  const COMO: Record<string, string> = { baixado: "Baixado", email: "E-mail", automatico: "Automático" };

  if (s.lista.isLoading) return <Spinner />;
  if (estadoDaLista(s.lista, false) === "erro") return <ErroCarregar q={s.lista} oque="os pacotes gerados" />;
  if (s.itens.length === 0) {
    return (
      <div className="f15b-aviso" data-tom="info" data-testid="pacote-hist-vazio">
        <div className="f15b-aviso-topo"><ClockCounterClockwise aria-hidden="true" /><span>Nenhum pacote gerado ainda</span></div>
        <span className="f15b-mudo">Cada pacote baixado, enviado manualmente ou automaticamente aparece aqui, com o resultado do envio.</span>
        <div className="f15b-acoes">
          <Button type="button" className="cel-bt" onClick={irGerar}>Gerar o primeiro pacote</Button>
        </div>
      </div>
    );
  }

  return (
    <div className="f15b-form" data-testid="pacote-historico">
      {s.nodeConfirm}
      <ul className="f15b-lista-itens">
        {s.itens.map((x) => (
          <li key={x.id} className="f15b-item" data-testid="pacote-linha">
            <div className="f15b-item-topo">
              <b>{x.mes_nome}</b>
              <SeloPacote p={x} />
            </div>
            <small>{x.lojas} · {milharPacote(x.qtd_xml)} XML · {COMO[x.como]} · {dataHoraBR(x.criado_em)}</small>
            {(x.email_para || x.ator_nome) && <small>{x.email_para || x.ator_nome}</small>}
            {(x.envio_erro || x.erro) && <small className="f15b-erro">{x.envio_erro || x.erro}</small>}
            <div className="f15b-acoes">
              {x.situacao === "falhou" && x.email_para && x.arquivo_disponivel ? (
                <Button type="button" className="cel-bt" carregando={s.ocupadoId === x.id} onClick={() => void s.reenviar(x)}>
                  <ArrowsClockwise className="ic" />
                  Reenviar
                </Button>
              ) : x.arquivo_disponivel && x.status === "pronto" ? (
                <>
                  <Button type="button" className="cel-bt" onClick={() => void s.baixarPacote(x)} disabled={s.baixando} aria-label={`Baixar novamente ${x.mes_nome}`}>
                    <DownloadSimple className="ic" />
                    Baixar ZIP
                  </Button>
                  {!lerSuporte() && (
                    <Button type="button" className="cel-bt" onClick={() => s.setLinkDe(x)} aria-label={`Link do pacote de ${x.mes_nome}`}>
                      <LinkSimple className="ic" />
                      Link
                    </Button>
                  )}
                </>
              ) : null}
            </div>
          </li>
        ))}
      </ul>
      <p className="f15b-mudo">São armazenados os últimos 12 meses.</p>
      <Folha aberta={!!s.linkDe} titulo={`Link do pacote${s.linkDe ? ` de ${s.linkDe.mes_nome}` : ""}`} onFechar={() => s.setLinkDe(null)}>
        {s.linkDe && <LinkPublico tipo="pacote_contador" id={s.linkDe.id} pode={s.podeLink} mostrarLink />}
      </Folha>
    </div>
  );
}

export default function PacoteContadorCelular({ onClose, aba: abaInicial = "gerar" }: { onClose: () => void; aba?: AbaPacote }) {
  const [aba, setAba] = useEstadoDaTela<AbaPacote>("pacote-contador:aba", abaInicial);
  return (
    <Folha aberta titulo="Pacote do contador" onFechar={onClose}>
      <div className="f15b-folha f15b-form">
        <Tabs<AbaPacote>
          className="cel-partes"
          value={aba}
          onChange={setAba}
          items={[
            { value: "gerar", label: "Gerar pacote" },
            { value: "auto", label: "Envio automático" },
            { value: "hist", label: "Histórico" },
          ]}
        />
        {aba === "gerar" && <GerarCel irHistorico={() => setAba("hist")} />}
        {aba === "auto" && <AutomaticoCel />}
        {aba === "hist" && <HistoricoCel irGerar={() => setAba("gerar")} />}
      </div>
    </Folha>
  );
}
