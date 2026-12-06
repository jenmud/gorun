"""Spoken script, one entry per scene id in build.py. Paragraph breaks ("\n") become longer pauses."""

NARRATION = {
    "intro": (
        "Welcome back! In this video, we'll start a Gorunfile without writing it by hand, "
        "run one task on servers with different Linux distributions, and check everything before the first real run.\n"
        "We'll use four new tools: gorun dash init, the task library, lint and doctor.\n"
        "Same synthetic voice as before. The servers are stand-ins on one machine that only echo what they'd run, "
        "but every command and every page is the real thing."
    ),
    "init": (
        "Let's start from nothing. Gorun dash init writes a new Gorunfile. In a terminal, it asks for your servers, "
        "the login, and some starting tasks. Here we answer with flags instead: three servers, the deploy user, "
        "and three tasks from the library: nginx as a service, fail two ban, and facts.\n"
        "It never overwrites a file, it checks that what it wrote loads, and it tells you what to run next.\n"
        "Look at what it wrote. A setup bundle with the tasks, a server group with the login, and the servers. "
        "And each task has a part for each distribution: one for Ubuntu and Debian, one for Red Hat and its rebuilds, "
        "one for Alpine, and one for Arch. It doesn't ask which distribution you run, because it doesn't need to.\n"
        "In the web dashboard, the Gorunfiles page has the same thing, as a guided form."
    ),
    "library": (
        "Those tasks came from the task library, which is built into gorun. Gorun dash library lists it: "
        "packages and services, Docker, fail two ban, a firewall port, automatic updates, chrony, the time zone, a disk alert, "
        "and facts, which reports what each server is: its distribution, kernel, CPUs, memory, disk, uptime and addresses.\n"
        "Every entry has a check, so it's skipped when there's nothing to do, and a verify, so it fails if the change didn't take.\n"
        "Dash add puts an entry into a Gorunfile you already have, with its values, like port four four three for the firewall. "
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
        "Before you run anything, lint the file. Gorun dash lint finds mistakes that loading it doesn't: "
        "an apt get or a pacman that would wait for an answer, a secret written into the file, a command that needs sudo without it, "
        "a task that uses another distribution's tools, and tasks that nothing runs.\n"
        "Each finding says why it matters, and shows the line it's about. Here, piping a download straight into a shell "
        "runs whatever that U R L serves, every time. So download it, check its checksum, then run it.\n"
        "Lint exits with one on an error, so it fits a C I pipeline. And the Lint page shows the same."
    ),
    "doctor": (
        "Lint checks the file. Doctor checks the servers, and changes nothing. Gorun dash doctor connects to each one, "
        "and checks who it logs in as, which distribution and release it runs, and whether every task has a part for it. "
        "Then passwordless sudo, free disk space, the clock, and systemd, or open R C on Alpine.\n"
        "Every problem comes with what to run to fix it. Here, sudo asks for a password, and the disk is nearly full.\n"
        "It warns about a release older than the library supports, and about a distro setting that doesn't match what the server really runs, "
        "because then the wrong part would run. The Doctor page does the same from the browser."
    ),
    "outro": (
        "So that's how to start and check. Gorun dash init writes a Gorunfile, the library gives you tested tasks for every distribution, "
        "and each server runs its own part. Lint checks the file, and doctor checks the servers.\n"
        "Thanks so much for watching, and I'll see you next time!"
    ),
}
