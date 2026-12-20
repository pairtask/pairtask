"""Read-only Pairtask DNS diagnostics. Never change a resolver or contact a peer."""

import getpass
import ipaddress
import re
import sys

import sandbox_dns_probe as probe


PUBLIC = "registry.terraform.io"
LABEL = re.compile(r"[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?")


def read_service():
    """Only a host name, never a URL, credentials or an argument for a subprocess."""
    if sys.stdin.isatty():
        raw = getpass.getpass("Service hostname (hidden): ")
    else:
        raw = sys.stdin.readline(256)
    value = raw.rstrip("\r\n")
    try:
        ipaddress.ip_address(value)
    except ValueError:
        return service_hostname(value)
    print("Service is an IP address. No service lookup needed.")
    return None


def service_hostname(value):
    name = value[:-1] if value.endswith(".") else value
    if len(name) > 253 or not all(LABEL.fullmatch(s) for s in name.split(".")):
        raise ValueError("Enter one hostname without a scheme, port or path")
    if all(s.isdigit() for s in name.split(".")):
        raise ValueError("Enter a hostname or a valid IP address")
    return value


def check_selection(expected):
    if not expected:
        print("VM profile uses default DNS forwarding.")
        return True
    actual = probe.vm_servers()
    if not actual:
        print("Could not verify the VM's active nameservers against the saved profile.")
        return False
    if actual != expected:
        print("The VM's active nameservers differ from the saved profile. Check the VM before changing DNS.")
        return False
    print("The VM's nameservers match the saved profile.")
    return True


def compare(label, name, connector, allow_guest=True):
    mac = probe.lookup(name)
    print(f"{label} on Mac: {mac}")
    if mac != probe.OK:
        print("Check the Mac's network or VPN first. No further lookup for this name.")
        return False
    if not allow_guest:
        print("Skipped this name in the VM and connector until the saved resolver is verified.")
        return False
    vm = probe.lookup(name, probe.VM)
    print(f"{label} in VM: {vm}")
    if connector is None:
        return vm == probe.OK
    if isinstance(connector, str):
        return False
    through = probe.lookup(name, connector)
    print(f"{label} in connector: {through}")
    return vm == probe.OK and through == probe.OK


def diagnose(project, expected, service_stdin):
    service = read_service() if service_stdin else None
    connector = probe.connector(project)
    if connector is None:
        print("No pairing connector in this project. Checking the Mac and VM only.")
    elif isinstance(connector, str):
        print(f"Pairing connector: {connector}. Its DNS is unverified.")
    selected = check_selection(expected)
    public = compare("Public lookup", PUBLIC, connector)
    private = True
    if service and service.lower().rstrip(".") != PUBLIC:
        private = compare("Service lookup", service, connector, selected)
    print("These checks only test name resolution. They do not test a peer's connection or pause state.")
    if not all((selected, public, private)):
        raise ValueError("DNS check incomplete or failed. No settings changed. See docs/sandbox-storage.md.")
