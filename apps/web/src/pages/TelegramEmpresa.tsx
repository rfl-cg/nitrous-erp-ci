import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErro } from "../lib/erro";
import { telegram } from "../lib/telegram";
import { ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { Field, Input, Select, Spinner, Switch, useToast } from "../ui/ui";
import { useMarcarSujo } from "./secoesNoCelular";

/**
 * Telegram da empresa (CON-11), em Configurações › Canais de mensagem: a chave da empresa, qual bot atende (o da plataforma ou um próprio,
 * com o token no cofre), a saúde da conexão e quantas pessoas e clientes estão conectados. O token só entra: nunca volta.
 */
export function TelegramEmpresa({ podeEditar }: { podeEditar: boolean }) {
  const toast = useToast();
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["telegram-empresa"], queryFn: telegram.empresa, retry: false });
  const [modo, setModo] = useState<"plataforma" | "proprio" | null>(null);
  const [token, setToken] = useState("");
  useMarcarSujo(token.trim() !== "");
  const e = q.data;
  const atual = modo ?? e?.modo ?? "plataforma";
  const salvar = useMutation({
    mutationFn: (v: { ativo: boolean }) => telegram.salvarEmpresa(atual, v.ativo, token),
    onSuccess: (r) => {
      setToken("");
      setModo(null);
      qc.setQueryData(["telegram-empresa"], r);
      toast(r.ativo ? "Telegram ativado." : "Telegram salvo.");
    },
    onError: (x) => toast(msgErro(x, "Não foi possível salvar o Telegram.")),
  });
  const verificar = useMutation({
    mutationFn: telegram.verificar,
    onSuccess: (r) => {
      qc.setQueryData(["telegram-empresa"], r);
      toast(r.erro ? "A conexão tem um problema." : "Conexão saudável.");
    },
    onError: (x) => toast(msgErro(x, "Não foi possível testar agora.")),
  });

  if (q.isPending) return <Spinner />;
  if (estadoDaLista(q, false) === "erro") return <ErroCarregar q={q} oque="o Telegram da empresa" />;
  if (!e) return null;
  return (
    <section className="cm-canal" data-testid="canal-telegram" data-ativo={e.ativo ? "1" : "0"}>
      <header>
        <h2>Telegram</h2>
        {e.ativo ? <span className="status s-ok">Ativado</span> : <span className="status s-draft">Desativado</span>}
      </header>
      <p className="muted">Avisos, aprovações e conversa com o Assistente para a equipe. Clientes participam apenas se aceitarem pelo bot.</p>
      <div className="cm-form">
        <Field label="Bot" hint={atual === "plataforma" && !e.plataforma_disponivel ? "Este ambiente não tem o bot da plataforma: use um bot próprio." : "O bot da plataforma serve a todas as empresas. O bot próprio usa o seu @BotFather."}>
          <Select
            value={atual}
            onChange={(ev) => setModo(ev.target.value as "plataforma" | "proprio")}
            disabled={!podeEditar}
            options={[{ value: "plataforma", label: "Bot da plataforma Nitrous" }, { value: "proprio", label: "Bot próprio da empresa" }]}
            aria-label="Bot do Telegram"
          />
        </Field>
        {atual === "proprio" && (
          <Field label="Token do bot" hint={e.tem_token ? "Já há um token armazenado no cofre; deixe vazio para mantê-lo." : "O @BotFather entrega o token ao criar o bot."}>
            <Input type="password" autoComplete="off" value={token} onChange={(ev) => setToken(ev.target.value)} disabled={!podeEditar} placeholder={e.tem_token ? "•••••••• (armazenado)" : "123456:ABC..."} aria-label="Token do bot do Telegram" />
          </Field>
        )}
        {e.bot && <p className="muted" data-testid="telegram-bot">Bot: <b>{e.bot}</b></p>}
        <label className="cm-ativo">
          <span>Ativado</span>
          <Switch checked={e.ativo} onChange={(v) => podeEditar && !salvar.isPending && salvar.mutate({ ativo: v })} label="Telegram ativado" />
        </label>
        <p className="muted" data-testid="telegram-contagem">
          {e.vinculos_equipe} pessoa(s) da equipe e {e.vinculos_clientes} cliente(s) conectados.
          {!e.aviso_clientes && " O envio automático de avisos a clientes está desativado neste ambiente."}
        </p>
        {e.erro && <div className="cm-erro" role="alert" data-testid="telegram-erro">{e.erro}</div>}
        {podeEditar && (
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            <button className="btn" onClick={() => salvar.mutate({ ativo: e.ativo })} disabled={salvar.isPending} data-testid="telegram-salvar">Salvar</button>
            {e.modo === "proprio" && <button className="btn" onClick={() => verificar.mutate()} disabled={verificar.isPending} data-testid="telegram-verificar">Testar conexão</button>}
          </div>
        )}
      </div>
    </section>
  );
}
