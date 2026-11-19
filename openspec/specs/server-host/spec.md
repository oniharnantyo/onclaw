# server-host Specification

## Purpose

The `server-host` capability is the server build's serve front: how the
public listen address and bearer token resolve at startup, and the
dotenv-file loading that feeds them. It pins the precedence contract between
dotenv files, the OS environment, and explicit flags so launch recipes
(systemd units, Docker, plain shells) behave identically.

## Requirements

### Requirement: Serve options resolve in a fixed precedence

The serve options (public address, bearer token, dotenv-file path) MUST
resolve against four layers in a fixed order: explicit flags win over the OS
environment, the OS environment wins over the dotenv file, and the dotenv
file wins over the built-in defaults (loopback address, gate off). The
resolved result MUST be the same whichever single layer supplies a value.

#### Scenario: Dotenv fills gaps behind the OS environment

- **WHEN** a dotenv file sets `BUDDIES_TOKEN` and the OS environment already
  has `BUDDIES_ADDR` set, with no flags given
- **THEN** the address comes from the OS environment and the token comes from
  the dotenv file

#### Scenario: A flag overrides every other layer

- **WHEN** the address is set in the OS environment and in the dotenv file,
  and the serve invocation passes an explicit address flag
- **THEN** the flag's address is used

### Requirement: The default dotenv file is optional

With no dotenv-file path configured, the server SHALL attempt `.env` in its
working directory. A missing default file MUST be a silent no-op: the server
starts normally and nothing is logged about dotenv loading. The
zero-configuration loopback flow is unchanged when no file exists.

#### Scenario: No file present starts normally

- **WHEN** the server starts in a working directory with no `.env` file and
  no dotenv-file path configured
- **THEN** the server starts with the built-in defaults and no dotenv error
  surfaces

#### Scenario: A default file applies its unset variables

- **WHEN** a `.env` file in the working directory sets `BUDDIES_ADDR` and
  nothing else supplies an address
- **THEN** the server serves on the file's address

### Requirement: An explicit dotenv file must load

A dotenv-file path supplied explicitly — the serve flag or its environment
form — names a file the server MUST load. A path that cannot be read or
parsed MUST fail startup with an error naming the path; the server MUST NOT
fall back to the default file or continue without it.

#### Scenario: A missing explicit file fails startup

- **WHEN** the serve invocation names a dotenv-file path that does not exist
- **THEN** startup fails with an error naming that path, and no server starts

#### Scenario: An explicit path overrides the default location

- **WHEN** the working directory has a `.env` file and the serve invocation
  names a different existing dotenv-file path
- **THEN** exactly the named file is loaded (the default location is ignored)

### Requirement: Dotenv values never override the real environment

Variables already present in the OS environment MUST keep their values after
dotenv loading; the file only adds variables the environment does not
define. Loading MUST NOT mutate a variable the process inherited.

#### Scenario: An inherited variable survives a conflicting file value

- **WHEN** the OS environment sets `BUDDIES_TOKEN=real` and the dotenv file
  sets `BUDDIES_TOKEN=file`
- **THEN** the gate uses `real`

### Requirement: Dotenv loading keeps values out of logs

A successful load SHALL log the file path only. Keys' values MUST NOT appear
in logs — the dotenv file is expected to carry secrets (bearer tokens,
provider keys), so the log line must not leak them even at debug level.

#### Scenario: The load log line names the path and nothing else

- **WHEN** a dotenv file containing a token value loads successfully
- **THEN** the startup log names the file path and contains no variable
  values
