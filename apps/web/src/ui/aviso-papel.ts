/**
 * A11Y-23 (WCAG 4.1.3): o papel que o leitor de tela dá ao aviso (`ToastItem`).
 * O erro é `alert` (região viva assertiva: interrompe a fala); o sucesso e o aviso com ação ficam `status` (educado).
 * Cada aviso já é uma região viva, por isso o contêiner `.toasts` não leva `aria-live`.
 */
export const papelDoAviso = (tipo: "ok" | "erro"): "alert" | "status" => (tipo === "erro" ? "alert" : "status");
