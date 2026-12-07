/** @type {import('tailwindcss').Config} */
export default {
  content: ["./index.html", "./src/**/*.{ts,tsx}"],
  theme: {
    extend: {
      colors: {
        brand: {
          50: "#F0FAF4",
          100: "#DDF4E8",
          700: "#0B7A4B",
          800: "#08643E",
          900: "#064E32",
        },
        surface: "#FFFFFF",
        "surface-muted": "#F4F6F3",
        bg: "#F7F8F6",
        border: "#E5E9E5",
        text: "#17211B",
        "text-muted": "#68736C",
        success: "#16834A",
        warning: "#B7791F",
        danger: "#C43D3D",
        info: "#3976C6",
      },
      borderRadius: {
        sm: "8px",
        md: "12px",
        lg: "18px",
      },
      boxShadow: {
        card: "0 2px 8px rgba(20, 40, 28, .06)",
        popover: "0 12px 32px rgba(20, 40, 28, .14)",
      },
    },
  },
  plugins: [],
};