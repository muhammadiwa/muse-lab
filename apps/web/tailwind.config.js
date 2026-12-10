/** @type {import('tailwindcss').Config} */
// Tokens mirror the Stitch design system (project 8134263591593477607,
// screens 01-05): Poppins/Source Code Pro, primary #078443, radius 6/10/12/16/20.
export default {
  content: ["./index.html", "./src/**/*.{ts,tsx}"],
  theme: {
    extend: {
      colors: {
        brand: {
          50: "#E7F6ED",
          100: "#E7F6ED",
          700: "#078443",
          800: "#056B36",
          900: "#04522A",
        },
        mint: "#B9EBCB",
        surface: "#FFFFFF",
        "surface-low": "#F9FCFA",
        "surface-muted": "#F1F6F3",
        bg: "#F5F8F6",
        border: "#E4EBE6",
        text: "#17251D",
        "text-muted": "#536058",
        success: "#078443",
        warning: "#D97706",
        danger: "#DC2626",
        info: "#2563EB",
      },
      borderRadius: {
        sm: "6px",
        md: "12px",
        lg: "16px",
        xl: "20px",
        card: "16px",
      },
      boxShadow: {
        card: "0 3px 14px -3px rgba(23, 37, 29, .05)",
        popover: "0 12px 32px rgba(23, 37, 29, .14)",
        auth: "0 24px 60px -24px rgba(23, 37, 29, .18)",
      },
      fontFamily: {
        sans: ['"Poppins"', 'ui-sans-serif', "system-ui", "-apple-system", '"Segoe UI"', "Roboto", "sans-serif"],
        display: ['"Poppins"', "sans-serif"],
        mono: ['"Source Code Pro"', "monospace"],
      },
    },
  },
  plugins: [],
};
