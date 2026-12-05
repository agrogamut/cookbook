# Run with Rscript generate.R /path/to/pinned/anthro output.csv /path/to/pinned/anthroplus.
# Only the official implementation computes expected scores.
args <- commandArgs(trailingOnly = TRUE)
cat(R.version.string, "\n")
stopifnot(length(args) == 3)
root <- args[[1]]
stopifnot(Sys.getenv("WHO_ANTHRO_REVISION") ==
  "b776d8a12b1c97369c748b561159fd2ec4f4db58")
files <- scan(text = read.dcf(file.path(root, "DESCRIPTION"))[1, "Collate"], what = "", quiet = TRUE)
for (file in files) source(file.path(root, "R", file))
load(file.path(root, "R", "sysdata.rda"))
stopifnot(Sys.getenv("WHO_ANTHROPLUS_REVISION") == "7cfcdb39026e9a55de55732bc3cf14c82261bcf7")
source(file.path(args[[3]], "R", "zscores.R"))
load(file.path(args[[3]], "R", "sysdata.rda"))

cases <- data.frame()
add <- function(id, sex, age, weight, lenhei, measure, headc = 45, oedema = "n") {
  cases <<- rbind(cases, data.frame(id, sex, age, weight, lenhei, measure, headc, oedema))
}
for (sex in 1:2) {
  for (age in c(0, 1, 273, 274, 730, 731, 1825, 1826, 1827, 1856, 1857)) {
    lh <- if (age < 2) 50 else if (age < 300) 70 else if (age < 731) 85 else 100
    wt <- if (age < 2) 3.3 else if (age < 300) 8 else if (age < 731) 11 else 15
    hc <- if (age < 2) 34 else if (age < 300) 43 else 48
    for (position in c("l", "h")) {
      for (factor in c(.3, 1, 2, 3)) {
        add(paste("age", sex, age, position, factor, sep = "-"), sex, age, wt*factor, lh, position, hc)
      }
    }
  }
  for (lh in c(44.999, 45, 45.05, 45.1, 65.01, 87.35, 109.9, 109.95, 110, 110.001)) {
    add(paste("wfl", sex, lh, sep = "-"), sex, 300, 8, lh, "l")
  }
  for (lh in c(64.999, 65, 65.05, 65.1, 87.35, 119.9, 119.95, 120, 120.001)) {
    add(paste("wfh", sex, lh, sep = "-"), sex, 900, 15, lh, "h")
  }
  add(paste0("edema-", sex), sex, 900, 15, 95, "h", 48, "y")
  add(paste0("convert-upper-", sex), sex, 900, 15, 120.7, "l", 48)
  add(paste0("convert-lower-", sex), sex, 300, 8, 44.3, "h", 43)
  for (age in c(1826, 1827, 1856, 1857, 3652, 3653, 3682, 3683, 6939, 6940, 6970, 6971)) {
    for (factor in c(.3, 1, 2, 3)) {
      add(paste("older", sex, age, factor, sep = "-"), sex, age, 30*factor, 130, "h", 50)
    }
  }
}
expected <- with(cases, anthro_zscores(sex, age, FALSE, weight, lenhei, measure, headc, oedema = oedema))
older <- cases$age / 30.4375 >= 60
old <- with(cases[older, ], anthroplus_zscores(sex, age / 30.4375, oedema, lenhei, weight))
expected[older, c("zwei", "zlen", "zbmi", "fwei", "flen", "fbmi")] <- old[c("zwfa", "zhfa", "zbfa", "fwfa", "fhfa", "fbfa")]
expected[older, c("zhc", "zwfl", "fhc", "fwfl")] <- NA_real_
expected$clenhei[older] <- cases$lenhei[older]
cases$reference <- ifelse(older, "who2007", "cgs")
write.csv(cbind(cases, expected[c("clenhei", "c9mo_flag", "zwei", "zlen", "zbmi", "zhc", "zwfl", "fwei", "flen", "fbmi", "fhc", "fwfl")]), args[[2]], row.names = FALSE, na = "")
