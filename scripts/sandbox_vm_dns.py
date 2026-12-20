"""Preview and record custom DNS resolvers for the managed macOS VM."""

import platform

from sandbox_colima_config import configured_dns, resolver_ip, with_dns
from sandbox_vm_size import rewrite_profile


def add_args(parser):
    parser.add_argument("--service-stdin", action="store_true",
                        help="dns-check only. Read one service hostname on stdin for a second lookup")
    dns = parser.add_mutually_exclusive_group()
    dns.add_argument("--dns", action="append", type=resolver_ip,
                     help="Resolver IP for dns-plan or dns-apply; repeat for multiple resolvers")
    dns.add_argument("--default-dns", action="store_true", help="Restore Colima's default DNS forwarding")


def validate_args(parser, args):
    has_choice = bool(args.dns or args.default_dns)
    if args.service_stdin and args.action != "dns-check":
        parser.error("--service-stdin applies only to dns-check")
    if args.action in ("dns-plan", "dns-apply"):
        if not has_choice:
            parser.error("dns-plan and dns-apply require --dns IP or --default-dns")
    elif has_choice:
        parser.error("--dns and --default-dns apply only to dns-plan and dns-apply")


def managed_directory(locate):
    if platform.system() != "Darwin":
        raise ValueError("The managed VM's DNS configuration is for macOS")
    directory = locate()
    if not directory.exists():
        raise ValueError("No managed pairtask VM yet; pairtask vm apply first")
    return directory


def configure(args, locate, profile_config, require_stopped):
    directory = managed_directory(locate)
    servers = args.dns or []
    current = profile_config(directory, recovery_dns=servers)
    desired = with_dns(current, servers)
    before = ", ".join(configured_dns(current)) or "Colima default"
    after = ", ".join(servers) or "Colima default"
    print(f"VM DNS: {before} → {after}", flush=True)
    if args.action == "dns-plan":
        print("Preview only. Stop the dedicated VM before dns-apply.")
        return
    apply(directory, current, desired, require_stopped)


def apply(directory, current, desired, require_stopped):
    if desired == current:
        print("Resolver selection already saved.")
        return
    require_stopped()
    rewrite_profile(directory, desired)
    print("Resolver selection saved. Start the dedicated VM with pairtask vm apply.")
