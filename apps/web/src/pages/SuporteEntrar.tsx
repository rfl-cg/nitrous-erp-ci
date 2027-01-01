import { useEffect, useState } from "react";
import { encerrarSuporteNaAba, guardarSuporte, TELA_SUPORTE } from "../lib/suporte";

// CD-17: o console do dono abre este endereço com o código de uso único no fragmento (não vai ao servidor nem a registros).
// Sem código, é a tela de «acesso encerrado».
let troca: Promise<void> | null = null; // o código vale uma vez: os efeitos repetidos esperam a mesma troca

async function trocar(codigo: string) {
  const r = await fetch("/v1/auth/suporte/entrar", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ codigo }) });
  if (!r.ok) throw new Error("código recusado");
  const t = (await r.json()) as { access_token: string; vale_segundos: number };
  if (!guardarSuporte({ token: t.access_token, fim: Date.now() + t.vale_segundos * 1000 })) throw new Error("sem armazenamento");
  window.location.replace("/");
}

export function SuporteEntrar() {
  const [codigo] = useState(() => new URLSearchParams(window.location.hash.slice(1)).get("codigo"));
  const [falhou, setFalhou] = useState(false);
  useEffect(() => {
    if (!codigo && !troca) return;
    if (!troca) {
      window.history.replaceState(null, "", TELA_SUPORTE); // o código não fica no histórico
      encerrarSuporteNaAba(); // a aba já é de suporte, mesmo que o código falhe
      troca = trocar(codigo!);
    }
    troca.catch(() => setFalhou(true));
  }, [codigo]);
  return (
    <main className="suporte-entrar" style={{ maxWidth: 420, margin: "64px auto", padding: "0 20px" }}>
      <h1 style={{ fontSize: 20 }}>Acesso de suporte</h1>
      <p role={falhou ? "alert" : "status"}>
        {falhou
          ? "Este link expirou ou já foi usado. Abra um novo acesso pelo console."
          : codigo || troca
            ? "Abrindo a conta somente para consulta…"
            : "O acesso de suporte terminou. Pode fechar esta aba."}
      </p>
    </main>
  );
}
