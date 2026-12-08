import type { Metadata } from "next";
import { Nunito } from "next/font/google";
import "./globals.css";
import "@/styles/components.scss";
import "@/styles/utilities.scss";

const nunito = Nunito({
  subsets: ["latin"],
  variable: "--font-nunito",
  weight: ["400", "500", "600", "700", "800"],
});

export const metadata: Metadata = {
  title: "AcreRisk — parcel loan screening",
  description:
    "Screen any farmer’s land history for loan risk, then explain the score from seasonal field records.",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" className={`${nunito.variable} h-full`}>
      <body className="min-h-full font-sans antialiased">{children}</body>
    </html>
  );
}
