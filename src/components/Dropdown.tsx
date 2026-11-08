import {
  cloneElement,
  type ReactElement,
  type ReactNode,
  useEffect,
  useRef,
  useState,
} from "react";

type DropdownProps = {
  trigger: ReactElement<{ onClick?: () => void }>;
  children: ReactNode;
  align?: "left" | "right";
};

export function Dropdown({ trigger, children, align }: DropdownProps) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    function handleClick(e: MouseEvent) {
      if (ref.current && !ref.current.contains(e.target as Node)) {
        setOpen(false);
      }
    }
    document.addEventListener("mousedown", handleClick);
    return () => document.removeEventListener("mousedown", handleClick);
  }, [open]);

  return (
    <div className="dropdown" ref={ref}>
      <div>
        {cloneElement(trigger, {
          onClick: () => setOpen((prev) => !prev),
        })}
      </div>
      {open && (
        <div
          role="menu"
          className={`dropdown-menu${align === "right" ? " dropdown-menu-right" : ""}`}
          onClick={() => setOpen(false)}
        >
          {children}
        </div>
      )}
    </div>
  );
}

export function DropdownItem({
  children,
  onClick,
  style,
}: {
  children: ReactNode;
  onClick?: () => void;
  style?: React.CSSProperties;
}) {
  return (
    <button
      type="button"
      className="dropdown-item"
      onClick={onClick}
      style={style}
    >
      {children}
    </button>
  );
}
