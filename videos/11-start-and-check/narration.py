"""Spoken script, one entry per scene id in build.py. Paragraph breaks ("\n") become longer pauses."""

NARRATION = {
    "intro": (
        "Welcome back! In this video, we'll start a Gorunfile without writing it by hand, "
        "run one task on servers with different Linux distributions, and check everything before the first real run.\n"
        "We'll use four commands: gorun init, gorun add for the task library, gorun doctor, and gorun why, for when a run fails. "
        "And for your very first server, the Get started wizard in the browser.\n"
        "Same synthetic voice as before. The servers are stand-ins on one machine that only echo what they'd run, "
        "but every command and every page is the real thing."
    ),
    "init": (
        "Let's start from nothing. Gorun init writes a new Gorunfile. In a terminal, it asks for your servers and the login, "
        "then logs in to each one to check it, before it offers any tasks. These addresses can't be reached from here, "
        "so it says so, and what to try. Fix it and check again, change the servers, or go on. "
        "When every server runs the same distribution, it offers only that distribution's tasks. "
        "And once it has written the file, it offers a dry run, and tells you what to run next: in the terminal, in the browser, and why a run failed.\n"
        "You can answer with options instead: three servers, the deploy user, "
        "and three tasks from the library: nginx as a service, fail two ban, and facts.\n"
        "It never overwrites a file, and it checks that what it wrote loads.\n"
        "Look at what it wrote. A setup bundle with the tasks, a server group with the login, and the servers. "
        "And each task has a part for each distribution: one for Ubuntu and Debian, one for Red Hat and its rebuilds, "
        "one for Alpine, and one for Arch. It doesn't ask which distribution you run, because it doesn't need to.\n"
        "In the web dashboard, the Gorunfiles page has the same thing, as a guided form."
    ),
    "setup": (
        "Brand new to gorun, with just one server? In the browser, Set up, Get started, takes you through your first run in three steps. "
        "Give the server's address and a name. If S S H already logs you in there, that's usually all it needs, because gorun logs in the same way. "
        "Add the S S H user when you normally type one, and a key only when S S H has to be told which. "
        "Leave the distribution on detect, and gorun reads it from the server.\n"
        "Step two connects over S S H and runs the same checks as doctor: who it logs in as, the distribution, sudo, disk space and the clock, "
        "with how to fix anything that failed. When it read the distribution, one click keeps it in the Gorunfile.\n"
        "Step three runs a small sample task that only reads, the hostname, the system and the uptime, and shows what it printed, "
        "with a link to the run in History. The Live page offers this until gorun has reached a server."
    ),
    "library": (
        "Those tasks came from the task library, which is built into gorun. Gorun add, on its own, lists it: "
        "packages and services, Docker, fail two ban, a firewall port, automatic updates, chrony, the time zone, a disk alert, "
        "and facts, which reports what each server is: its distribution, kernel, CPUs, memory, disk, uptime and addresses.\n"
        "Every entry has a check, so it's skipped when there's nothing to do, and a verify, so it fails if the change didn't take.\n"
        "Gorun add with a name puts an entry into the Gorunfile you already have, with its values, like port four four three for the firewall. "
        "And the Library page in the dashboard does the same, with a form for each entry."
    ),
    "parts": (
        "So how does one task run on different distributions? Here's our fleet: web one runs Ubuntu, app one runs Rocky, and cache one runs Alpine. "
        "The agent task has a part for each family: apt for Debian, dnf for Red Hat, and apk for Alpine.\n"
        "After connecting, gorun reads each server's slash etc slash O S release, once, and runs the part for its family. "
        "Derivatives match too, through I D like. And a distro setting on a server, or a group, names it instead.\n"
        "Run it, and each server says which part it ran. Templates can read it too, as dot O S dot I D and dot O S dot family.\n"
        "Older Gorunfiles don't change at all. A task without parts runs its own command everywhere, and nothing extra is read.\n"
        "In the dashboard, editing the task shows every part, with its own command, check and verify. "
        "And on Live, each task says which distribution it ran on, and which part."
    ),
    "lint": (
        "Before you run anything, check the file. Gorun doctor, with dash dash no S S H, finds mistakes that loading it doesn't: "
        "an apt get or a pacman that would wait for an answer, a secret written into the file, a command that needs sudo without it, "
        "a task that uses another distribution's tools, and tasks that nothing runs.\n"
        "Each finding says why it matters, and shows the line it's about. Here, piping a download straight into a shell "
        "runs whatever that U R L serves, every time. So download it, check its checksum, then run it.\n"
        "It exits with one on an error, so it fits a C I pipeline. And in the browser, it's under Check, Your Gorunfile."
    ),
    "doctor": (
        "Without that option, doctor checks the servers too, and changes nothing. It starts with the file's errors and warnings, then connects to each server, "
        "and checks who it logs in as, which distribution and release it runs, and whether every task has a part for it. "
        "Then passwordless sudo, free disk space, the clock, and systemd, or open R C on Alpine.\n"
        "Every problem comes with what to run to fix it. Here, sudo asks for a password, so it gives the line that allows it.\n"
        "It warns about a release older than the library supports, and about a distro setting that doesn't match what the server really runs, "
        "because then the wrong part would run. In the browser, that's Check, Your servers."
    ),
    "why": (
        "And when a run fails? Here, two servers can't install nginx, and the run ends by saying how to see why. "
        "Gorun why reads the run from the history. It lists each failed task, with the servers where it failed the same way, "
        "the command, the last lines it printed, and a likely fix. Here, it's the package manager's lock: "
        "on a new server, the automatic updates are often still running.\n"
        "Then what was skipped because of it, and the command that runs it again, on just those servers. "
        "When it doesn't recognise the error, it shows what the task printed, and doesn't guess."
    ),
    "outro": (
        "So that's how to start and check. Gorun init writes a Gorunfile, the library gives you tested tasks for every distribution, "
        "and each server runs its own part. Gorun doctor checks the file and the servers, and gorun why explains a failed run.\n"
        "Thanks so much for watching, and I'll see you next time!"
    ),
}
